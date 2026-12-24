package traffic

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSecretName(t *testing.T) {
	for _, n := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie", "X-Api-Key", "api_key",
		"access_token", "refreshToken", "X-CSRF-Token", "password", "newPassword", "sessionId", "JSESSIONID", "sig", "X-Sign",
		"key", "client_secret", "otp", "verification_code", "x-auth"} {
		if !SecretName(n) {
			t.Errorf("%s is not secret", n)
		}
	}
	for _, n := range []string{"Content-Type", "keyword", "monkey", "page", "Host", "author", "X-Trace", "user_agent", "zipcode", "codec"} {
		if SecretName(n) {
			t.Errorf("%s is secret", n)
		}
	}
}

func TestRedactHeaders(t *testing.T) {
	in := []Header{
		{"Authorization", "Bearer abcdefghijklmnop"},
		{"Cookie", "sid=1; theme=dark"},
		{"Set-Cookie", "session=abc; HttpOnly"},
		{"X-Api-Key", "k-123"},
		{"Content-Type", "application/json"},
		{"X-Forwarded", "token abcdefghijk1234"},
		{"X-Debug", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl"},
	}
	out := RedactHeaders(in)
	want := []string{Redacted, Redacted, Redacted, Redacted, "application/json", "token " + Redacted, Redacted}
	for i, h := range out {
		if h.Value != want[i] || h.Name != in[i].Name {
			t.Errorf("%s: %q, want %q", h.Name, h.Value, want[i])
		}
	}
	if in[0].Value != "Bearer abcdefghijklmnop" {
		t.Error("RedactHeaders changed its input")
	}
}

func TestRedactURL(t *testing.T) {
	cases := map[string]string{
		"https://api.example.com/v1/items?page=2&access_token=abc&q=shoes": "https://api.example.com/v1/items?page=2&access_token=" + Redacted + "&q=shoes",
		"https://u:hunter2@example.com/x":                                  "https://u:" + Redacted + "@example.com/x",
		"https://example.com/cb?code=4242&state=s":                         "https://example.com/cb?code=" + Redacted + "&state=s",
		"https://example.com/cb#access_token=secret123&state=ok":           "https://example.com/cb#access_token=" + Redacted + "&state=ok",
		"https://example.com/app#/cb?state=a+b%20c&access_token=secret123": "https://example.com/app#/cb?state=a+b%20c&access_token=" + Redacted,
		"https://example.com/docs#section-2":                               "https://example.com/docs#section-2",
		"https://example.com/plain":                                        "https://example.com/plain",
		"https://example.com/t/eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln":  "https://example.com/t/" + Redacted,
	}
	for in, want := range cases {
		if got := RedactURL(in); got != want {
			t.Errorf("RedactURL(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestRedactTextWhitespace(t *testing.T) {
	cases := map[string]string{
		"Bearer\tsecret_token_1234":        "Bearer " + Redacted,
		"Basic\nYWJjZGVmZ2hpamts":          "Basic " + Redacted,
		"token\r\nsecret_token_1234":       "token " + Redacted,
		"Authorization: Bearer   12345678": "Authorization: Bearer " + Redacted,
	}
	for in, want := range cases {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactBody(t *testing.T) {
	text, bin := RedactBody("application/json; charset=utf-8",
		[]byte(`{"user":"amy","password":"hunter2","code":0,"data":{"token":"t-1","items":[{"id":1,"secret":"s"}]},"session":{"id":"x","sid":"y"}}`))
	want := `{"code":0,"data":{"items":[{"id":1,"secret":"[redacted]"}],"token":"[redacted]"},"password":"[redacted]","session":"[redacted]","user":"amy"}`
	if bin || text != want {
		t.Errorf("json:\n%s\nwant\n%s", text, want)
	}
	text, _ = RedactBody("application/x-www-form-urlencoded", []byte("username=amy&password=hunter2&remember=1"))
	if text != "username=amy&password="+Redacted+"&remember=1" {
		t.Errorf("form: %s", text)
	}
	text, _ = RedactBody("", []byte(`{"apiKey":"k"}`))
	if text != `{"apiKey":"[redacted]"}` {
		t.Errorf("untyped json: %s", text)
	}
	text, _ = RedactBody("text/plain", []byte("Authorization: Bearer abcdefghijklmnop"))
	if text != "Authorization: Bearer "+Redacted {
		t.Errorf("text: %s", text)
	}
	if _, bin := RedactBody("image/png", []byte{0x89, 'P', 'N', 'G'}); !bin {
		t.Error("png is not binary")
	}
	if _, bin := RedactBody("", []byte{0, 1, 2, 0xff}); !bin {
		t.Error("bytes are not binary")
	}
}

// Secrets are found inside other text too: in a link that is not a whole
// URL of its own, and in JSON held in a string, a form field or a stream.
func TestRedactInside(t *testing.T) {
	headers := map[string]string{
		"/cb?access_token=s3cr3t&state=1":                        "/cb?access_token=[redacted]&state=1",
		"com.example.app:/oauth2redirect?code=s3cr3t&state=1":    "com.example.app:/oauth2redirect?code=[redacted]&state=1",
		"myapp:///cb#access_token=s3cr3t":                        "myapp:///cb#access_token=[redacted]",
		`<https://a.example/v1?page=2&sig=s3cr3t>; rel="next"`:   `<https://a.example/v1?page=2&sig=[redacted]>; rel="next"`,
		"https://a.example/go?to=%2Fcb%3Ftoken%3Ds3cr3t%26x%3D1": "https://a.example/go?to=%2Fcb%3Ftoken%3D[redacted]%26x%3D1",
		"https://a.example/go?to=%2Fcb%3Fpage%3D2&q=a%20b":       "https://a.example/go?to=%2Fcb%3Fpage%3D2&q=a%20b",
		"/items?page=2&keyword=code":                             "/items?page=2&keyword=code",
		`text/html; charset=utf-8`:                               `text/html; charset=utf-8`,
		`W/"abc?=1&=2"`:                                          `W/"abc?=1&=2"`,
		"/x?user%5Bpassword%5D=s3cr3t&user[token]=s3cr3t":        "/x?user%5Bpassword%5D=[redacted]&user[token]=[redacted]",
	}
	for in, want := range headers {
		if got := RedactHeaders([]Header{{"Location", in}})[0].Value; got != want {
			t.Errorf("header %s\n got %s\nwant %s", in, got, want)
		}
	}
	bodies := []struct{ name, ct, in, want string }{
		{"link in JSON", "application/json", `{"url":"https://a.example/f?X-Amz-Signature=s3cr3t&x=1"}`,
			`{"url":"https://a.example/f?X-Amz-Signature=[redacted]&x=1"}`},
		{"link in cut JSON", "application/json", `{"url":"https://a.example/f?x=1\u0026token=s3cr3t","y":`,
			`{"url":"https://a.example/f?x=1&token=[redacted]","y":`},
		{"links in a cut list", "application/json", `["https://a.example/f?x=1\u0026token=s3cr3t","https://a.ex`,
			`["https://a.example/f?x=1\u0026token=[redacted]","https://a.ex`},
		{"JSON in JSON", "application/json", `{"data":"{\"user\":\"amy\",\"token\":\"s3cr3t\",\"id\":1}"}`,
			`{"data":"{\"user\":\"amy\",\"token\":\"[redacted]\",\"id\":1}"}`},
		{"JSON in JSON in JSON", "application/json", `{"a":"{\"b\":\"{\\\"token\\\":\\\"s3cr3t\\\"}\"}"}`,
			`{"a":"{\"b\":\"{\\\"token\\\":\\\"[redacted]\\\"}\"}"}`},
		{"JSON in cut JSON", "application/json", `{"data":"{\"token\":\"s3cr3t\",\"id\":1}","x":`,
			`{"data":"{\"token\":\"[redacted]\",\"id\":1}","x":`},
		{"JSON cut inside a string", "application/json", `{"data":"{\"token\":\"s3cr3t\",\"id\":\`,
			`{"data":"{\"token\":\"[redacted]\",\"id\":"`},
		{"JSON in a form", "application/x-www-form-urlencoded", `v=1&data=%7B%22password%22%3A%22s3cr3t%22%7D`,
			`v=1&data=%7B%22password%22%3A%22[redacted]%22%7D`},
		{"event stream", "text/event-stream", "event: a\ndata: {\"id\":1,\"token\":\"s3cr3t\"}\n\n",
			"event: a\ndata: {\"id\":1,\"token\":\"[redacted]\"}\n\n"},
		{"JSONP", "application/javascript", `cb({"token":"s3cr3t","id":1})`, `cb({"token":"[redacted]","id":1})`},
		{"HTML", "text/html", `<a href="/x?a=1&amp;token=s3cr3t">x</a>`, `<a href="/x?a=1&amp;token=[redacted]">x</a>`},
		{"nothing secret", "application/json", `{"data":"{\"b\":1, \"a\":\"x\"}","q":"is a=b? yes & c=d","url":"/x?page=2"}`,
			`{"data":"{\"b\":1, \"a\":\"x\"}","q":"is a=b? yes & c=d","url":"/x?page=2"}`},
	}
	for _, c := range bodies {
		if got, _ := RedactBody(c.ct, []byte(c.in)); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// A link held in a parameter whose own name is no secret is looked into,
// written out or escaped, in a header, a request's URL and body text.
func TestRedactNestedLink(t *testing.T) {
	for in, want := range map[string]string{
		"/login?next=/cb?token=s3cr3t":                            "/login?next=/cb?token=[redacted]",
		"/login?next=/cb?page=2&x=1":                              "/login?next=/cb?page=2&x=1",
		"/login?next=%2Fcb%3Ftoken%3Ds3cr3t&x=1":                  "/login?next=%2Fcb%3Ftoken%3D[redacted]&x=1",
		"/login?next=%2Fcb%3Fpage%3D2%26q%3Da%20b":                "/login?next=%2Fcb%3Fpage%3D2%26q%3Da%20b",
		"/a?to=%2Fb%3Fto%3D%252Fc%253Ftoken%253Ds3cr3t":           "/a?to=%2Fb%3Fto%3D%252Fc%253Ftoken%253D[redacted]",
		"/login?next=%2Fcb%3Ftoken%3Ds3cr3t%2":                    "/login?next=%2Fcb%3Ftoken%3D[redacted]",
		"https://a.example/login?next=/cb?token=s3cr3t":           "https://a.example/login?next=/cb?token=[redacted]",
		"https://a.example/login?next=%2Fcb%3Ftoken%3Ds3cr3t%zz1": "https://a.example/login?next=%2Fcb%3Ftoken%3D[redacted]",
	} {
		if got := RedactHeaders([]Header{{"Location", in}})[0].Value; got != want {
			t.Errorf("header %s\n got %s\nwant %s", in, got, want)
		}
		got, _ := RedactBody("text/html", []byte(`<a href="`+in+`">x</a>`))
		if want := `<a href="` + want + `">x</a>`; got != want {
			t.Errorf("body %s\n got %s\nwant %s", in, got, want)
		}
	}
}

// Links nested deeper than Pinky looks are hidden, and take no long time.
func TestRedactDeepLinks(t *testing.T) {
	deep, js := "/cb?token=s3cr3t", `{"token":"s3cr3t"}`
	for range 12 {
		deep = "/cb?to=" + url.QueryEscape(deep)
		js = `{"a":"/cb?to=` + url.QueryEscape(js) + `"}`
	}
	start := time.Now()
	for _, in := range []string{deep, js, strings.Repeat("?a=", 5400) + "?token=s3cr3t"} {
		got, _ := RedactBody("text/plain", []byte(in))
		if strings.Contains(got, "s3cr3t") {
			t.Errorf("the secret shows in %.200s", got)
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}
