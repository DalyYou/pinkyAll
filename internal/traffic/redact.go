package traffic

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/url"
	"regexp"
	"strings"
)

// Redaction, on by default (docs/notes/traffic-capture.md, "Safety"): the
// values of headers, query parameters and body fields whose names say
// they hold a credential are replaced with Redacted before an agent sees
// them, and so are bearer tokens and JWTs wherever they appear. Names and
// the shape of the request stay, which is what an agent working out an
// app's API needs.

// Redacted replaces a secret value.
const Redacted = "[redacted]"

// secretExact are names that are secrets only when they are the whole name
// (after lowercasing and dropping '-', '_' and '.'): "key" is, "keyword"
// is not.
var secretExact = map[string]bool{
	"key": true, "sig": true, "sid": true, "code": true, "otp": true, "pwd": true, "pass": true,
	"pin": true, "ticket": true, "auth": true, "csrf": true, "xsrf": true, "cvv": true, "cvc": true,
	"jwt": true, "nonce": true, "sign": true,
}

// secretParts are names that are secrets wherever they appear in the name.
var secretParts = []string{
	"token", "secret", "password", "passwd", "passcode", "session", "signature", "apikey",
	"authorization", "authentication", "cookie", "credential", "privatekey", "accesskey",
	"cardnumber", "securitycode", "verificationcode", "otpcode", "smscode", "authcode",
}

// SecretName reports whether a header, parameter or field name says its
// value is a credential: Authorization, Cookie, Set-Cookie, X-Api-Key,
// access_token, password, sessionId, sig and the like.
func SecretName(name string) bool {
	n := strings.Map(func(r rune) rune {
		switch r {
		case '-', '_', '.', ' ':
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(name)))
	if n == "" {
		return false
	}
	if secretExact[n] {
		return true
	}
	// A leading "x" as in X-Auth or X-Sig.
	if strings.HasPrefix(n, "x") && secretExact[n[1:]] {
		return true
	}
	for _, p := range secretParts {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}

var (
	// reBearer finds a bearer or basic credential in free text.
	reBearer = regexp.MustCompile(`(?i)\b(bearer|basic|token)\s+[A-Za-z0-9._~+/=-]{8,}`)
	// reJWT finds a JSON Web Token: three base64url parts, the first a
	// JSON header ("eyJ").
	reJWT = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*`)
	// reLinkParam finds a query or fragment parameter of a link in free
	// text: what comes before its name ("&" also as HTML and JSON escape
	// it), its name and its value.
	reLinkParam = regexp.MustCompile(`(\?|#|&amp;|&|\\u0026)([\w.~%\[\]+-]{1,100})=([^\s&#"'<>\\]+)`)
)

// RedactText replaces bearer credentials, JWTs and the secret parameters
// of links in free text.
func RedactText(s string) string {
	return redactText(s, 0)
}

// maxLinkDepth is how many links held in one another's parameters are
// looked into. A deeper one that may hold a parameter is hidden whole, so
// that a body made to nest without end cannot keep Pinky busy.
const maxLinkDepth = 4

// redactText is RedactText for text held in depth links.
func redactText(s string, depth int) string {
	s = reBearer.ReplaceAllString(s, "${1} "+Redacted)
	s = reJWT.ReplaceAllString(s, Redacted)
	return reLinkParam.ReplaceAllStringFunc(s, func(p string) string {
		m := reLinkParam.FindStringSubmatch(p)
		if SecretName(unescape(m[2])) {
			return m[1] + m[2] + "=" + Redacted
		}
		return m[1] + m[2] + "=" + redactValue(m[3], depth)
	})
}

// redactValue redacts the link or JSON that the value of a parameter
// holds, escaped or not. A value without a secret stays as it is written.
func redactValue(value string, depth int) string {
	v := unescape(value)
	if depth >= maxLinkDepth {
		if strings.ContainsAny(v, "=%:") {
			return Redacted
		}
		return value
	}
	red := redactInside(v, depth+1)
	switch {
	case red == v:
		return value
	case v == value:
		return red
	}
	return strings.ReplaceAll(url.QueryEscape(red), url.QueryEscape(Redacted), Redacted)
}

// unescape is url.QueryUnescape that leaves an escape it cannot read, as
// one cut short at the end of a body, and reads the others.
func unescape(s string) string {
	if u, err := url.QueryUnescape(s); err == nil {
		return u
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+3 <= len(s) {
			if u, err := url.QueryUnescape(s[i : i+3]); err == nil {
				b.WriteString(u)
				i += 2
				continue
			}
		}
		if s[i] == '+' {
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// redactInside redacts text held in something else, a string, a parameter
// or a stream: the secret fields of any JSON in it, and what RedactText
// finds. depth is how many links hold it.
func redactInside(s string, depth int) string {
	return redactText(redactJSONText(s, depth), depth)
}

// RedactHeaders returns the headers with secret values replaced; a value
// that is a URL (Location, Referer, …) is redacted as one.
func RedactHeaders(hs []Header) []Header {
	out := make([]Header, len(hs))
	for i, h := range hs {
		v := h.Value
		switch {
		case SecretName(h.Name):
			v = Redacted
		case absoluteURL(v):
			v = RedactURL(v)
		default:
			v = redactInside(v, 0)
		}
		out[i] = Header{Name: h.Name, Value: v}
	}
	return out
}

// absoluteURL reports whether s is a URL with a scheme and a host.
func absoluteURL(s string) bool {
	if strings.ContainsAny(s, " \t") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme != "" && u.Host != ""
}

// RedactURL replaces the values of secret query and fragment parameters, a
// password in the URL's user info, and tokens anywhere in it. A URL that does
// not parse is redacted as text.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return RedactText(raw)
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), Redacted)
		}
	}
	if u.RawQuery != "" {
		u.RawQuery = redactQuery(u.RawQuery)
	}
	if frag := u.EscapedFragment(); frag != "" {
		if red := redactFragment(frag); red != frag {
			escaped := strings.ReplaceAll(red, Redacted, url.QueryEscape(Redacted))
			if unesc, err := url.PathUnescape(escaped); err == nil {
				u.Fragment = unesc
				u.RawFragment = escaped
			} else {
				u.Fragment = red
				u.RawFragment = ""
			}
		}
	}
	// url.String escapes the brackets of Redacted in user info and fragments.
	s := strings.ReplaceAll(u.String(), url.QueryEscape(Redacted), Redacted)
	return RedactText(s)
}

// redactFragment redacts secret parameters in a URL fragment, whether the
// fragment holds OAuth parameters directly (#access_token=...) or a hash route
// with a query (#/callback?access_token=...).
func redactFragment(frag string) string {
	if prefix, query, ok := strings.Cut(frag, "?"); ok {
		return prefix + "?" + redactQuery(query)
	}
	return redactQuery(frag)
}

// redactQuery redacts a query or a form body, keeping the order of its
// parameters. A parameter that holds a link or JSON has the secrets in it
// redacted.
func redactQuery(q string) string {
	parts := strings.Split(q, "&")
	for i, p := range parts {
		name, value, ok := strings.Cut(p, "=")
		if !ok {
			continue
		}
		if SecretName(unescape(name)) {
			parts[i] = name + "=" + Redacted
			continue
		}
		parts[i] = name + "=" + redactValue(value, 0)
	}
	return strings.Join(parts, "&")
}

// RedactBody redacts a body by its content type: JSON fields and form
// parameters with secret names, and in any text tokens, the secret
// parameters of links and the secret fields of JSON. A body that starts
// like JSON is read as JSON whatever its type; one that does not parse
// (cut at BodyMax) has its secret fields found in the text. A body that
// is not text is left out entirely: the result says its type and size
// instead (binary is true).
func RedactBody(contentType string, body []byte) (text string, binary bool) {
	mt, _, _ := mime.ParseMediaType(contentType)
	trimmed := bytes.TrimSpace(body)
	jsonish := len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')
	isJSON := mt == "application/json" || strings.HasSuffix(mt, "+json")
	if jsonish || isJSON {
		var v any
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&v); err == nil && !dec.More() {
			if out, err := marshalJSON(redactJSON(v)); err == nil {
				return RedactText(string(out)), false
			}
		}
		return redactInside(string(body), 0), false
	}
	switch {
	case mt == "application/x-www-form-urlencoded":
		return RedactText(redactQuery(string(body))), false
	case textual(mt, body):
		return redactInside(string(body), 0), false
	}
	return "", true
}

// textual reports whether a body reads as text.
func textual(mt string, body []byte) bool {
	switch {
	case strings.HasPrefix(mt, "text/"), strings.HasSuffix(mt, "+xml"), mt == "application/xml",
		mt == "application/javascript", mt == "application/graphql":
		return true
	case mt != "":
		return false
	}
	// No type: text when it is valid UTF-8 without control bytes.
	for _, r := range string(body) {
		if r == '�' || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}

// redactJSON replaces the values of secret fields, at any depth: a
// string, an object or a list whole, or a number (but a "code" number,
// which is mostly a status). Other fields are searched, and so is what a
// string holds.
func redactJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			switch x.(type) {
			case nil, bool:
			case json.Number:
				if SecretName(k) && !strings.EqualFold(k, "code") {
					t[k] = Redacted
				}
			default:
				if SecretName(k) {
					t[k] = Redacted
				} else {
					t[k] = redactJSON(x)
				}
			}
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = redactJSON(x)
		}
		return t
	case string:
		return redactInside(t, 0)
	}
	return v
}

// reJSONKey finds a JSON object key and its colon.
var reJSONKey = regexp.MustCompile(`"((?:[^"\\]|\\.){1,200})"\s*:\s*`)

// redactJSONText redacts the secret fields of JSON that does not parse,
// as a body cut short: each value of a field with a secret name, a
// string, a number or a whole object or list, up to where it ends or the
// text does. JSON held in the string of another field is redacted too.
// depth is how many links hold s.
func redactJSONText(s string, depth int) string {
	var b strings.Builder
	last := 0
	for _, m := range reJSONKey.FindAllStringSubmatchIndex(s, -1) {
		if m[0] < last {
			continue // inside a value already redacted
		}
		name := s[m[2]:m[3]]
		secret := SecretName(name)
		if !secret && !strings.HasPrefix(s[m[1]:], `"`) {
			continue
		}
		end := jsonValueEnd(s, m[1])
		if end == m[1] {
			continue
		}
		if !secret {
			if held, ok := unquoteJSON(s[m[1]:end]); ok {
				if red := redactInside(held, depth); red != held {
					if out, err := marshalJSON(red); err == nil {
						b.WriteString(s[last:m[1]])
						b.Write(out)
						last = end
					}
				}
			}
			continue
		}
		if strings.EqualFold(name, "code") && end > m[1] && s[m[1]] != '"' && s[m[1]] != '{' && s[m[1]] != '[' {
			continue // a status number
		}
		b.WriteString(s[last:m[1]])
		b.WriteString(`"` + Redacted + `"`)
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

// unquoteJSON reads a JSON string that may be cut short, in the middle of
// an escape too; ok is false when it is not one.
func unquoteJSON(s string) (text string, ok bool) {
	if json.Unmarshal([]byte(s), &text) == nil {
		return text, true
	}
	// The longest escape, \u0026, leaves at most five bytes when cut.
	for cut := 0; cut <= 5 && cut < len(s); cut++ {
		if json.Unmarshal([]byte(s[:len(s)-cut]+`"`), &text) == nil {
			return text, true
		}
	}
	return "", false
}

// jsonValueEnd returns where the JSON value starting at i ends: after a
// string, after the object or list that opens there (or at the end of s
// when it is cut), or before the next ',', '}' or ']'.
func jsonValueEnd(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '"':
		for j := i + 1; j < len(s); j++ {
			switch s[j] {
			case '\\':
				j++
			case '"':
				return j + 1
			}
		}
		return len(s)
	case '{', '[':
		depth, inStr := 0, false
		for j := i; j < len(s); j++ {
			c := s[j]
			switch {
			case inStr && c == '\\':
				j++
			case c == '"':
				inStr = !inStr
			case inStr:
			case c == '{' || c == '[':
				depth++
			case c == '}' || c == ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return len(s)
	}
	j := i
	for j < len(s) && !strings.ContainsRune(",}]\n", rune(s[j])) {
		j++
	}
	return j
}

// marshalJSON writes JSON without escaping HTML; encoding/json sorts map
// keys, so a redacted body reads the same each time.
func marshalJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}
