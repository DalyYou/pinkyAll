package policy

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/DIYgod/pinky/internal/screen"
)

// maxCommitWords bounds how long a Latin label may be and still count as a
// button: "Place order · $12.80" yes, a paragraph that happens to start with
// "Send" no.
const maxCommitWords = 6

// maxCJKRunes is the same bound for labels without spaces.
const maxCJKRunes = 14

// excludedStarts are phrases that start with a commit verb but are not
// commits, such as sort menus.
var excludedStarts = phrases("order by", "ordenar por", "sort by", "book mark", "post office", "send to back")

// tokenize lower-cases s and splits it into words of letters and digits,
// keeping in-word apostrophes and hyphens.
func tokenize(s string) []string {
	s = strings.ToLower(s)
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			b.WriteRune(r)
		case (r == '\'' || r == '’' || r == '-') && b.Len() > 0 && i+1 < len(rs) && unicode.IsLetter(rs[i+1]):
			if r == '’' {
				r = '\''
			}
			b.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// labelWords returns the words of a label without numbers, so prices and
// counts do not count towards its length.
func labelWords(label string) []string {
	var out []string
	for _, t := range tokenize(label) {
		if isNumber(t) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func isNumber(t string) bool {
	for _, r := range t {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return t != ""
}

// hasCJK reports whether s contains Han, Hiragana, Katakana or Hangul.
func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return true
		}
	}
	return false
}

// cjkCore strips whitespace, punctuation, symbols and digits from a CJK
// label: "去结算(3)" becomes "去结算", "立即支付 ¥12.80" becomes "立即支付".
func cjkCore(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsDigit(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func startsWithPhrase(ws []string, ps [][]string) bool {
	for _, p := range ps {
		if len(p) <= len(ws) && equalWords(ws[:len(p)], p) {
			return true
		}
	}
	return false
}

func equalWords(a, b []string) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func anyWord(ws []string, set map[string]bool) bool {
	for _, w := range ws {
		if set[w] {
			return true
		}
	}
	return false
}

func hasPrefixAny(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func hasSuffixAny(s string, suffixes []string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// cutLeadIns removes the words before a CJK label's verb that say when or
// how: "立即免密支付" is "支付".
func cutLeadIns(core string) string {
	for {
		rest := core
		for _, l := range cjkLeadIns {
			rest = strings.TrimPrefix(rest, l)
		}
		if rest == core {
			return core
		}
		core = rest
	}
}

// startsAction reports whether a CJK label's core starts with one of the
// verbs, also after a lead-in ("继续安装") or, in a label as short as a
// button's, a conjunction ("同意并支付", "確認して購入").
func startsAction(core string, verbs []string) bool {
	if hasPrefixAny(core, verbs) || hasPrefixAny(cutLeadIns(core), verbs) {
		return true
	}
	if len([]rune(core)) > maxCJKRunes {
		return false // a text that mentions the verb, not a button
	}
	for _, v := range verbs {
		for _, joint := range []string{"并", "並", "して", "하고", "및"} {
			if strings.Contains(core, joint+v) {
				return true
			}
		}
	}
	return false
}

// afterAffirmative returns what follows an affirmative word and "and" or
// "to": "pay" in "Yes, pay", "Agree and pay" and "Proceed to pay". It is
// empty for other labels.
func afterAffirmative(ws []string) []string {
	if len(ws) < 2 || !affirmativeWords[ws[0]] {
		return nil
	}
	if len(ws) > 2 && jointWords[ws[1]] {
		return ws[2:]
	}
	return ws[1:]
}

// isCommitLabel reports whether a button label is a commit, in any
// supported language.
func isCommitLabel(label string) bool {
	if label == "" {
		return false
	}
	if hasCJK(label) {
		core := cjkCore(label)
		if core == "" || len([]rune(core)) > maxCJKRunes || containsAny(core, cjkNegatives) {
			return false
		}
		if startsAction(core, cjkCommitPrefixes) {
			return true
		}
		// Mixed labels such as "Send 发送" fall through to the word check.
	}
	ws := labelWords(label)
	if len(ws) == 0 || len(ws) > maxCommitWords || anyWord(ws, negativeWords) {
		return false
	}
	if startsWithPhrase(ws, excludedStarts) {
		return false
	}
	if commitVerbs[ws[0]] || startsWithPhrase(ws, commitPhrases) {
		return true
	}
	// "Yes, delete", "OK, send it", "Agree and pay", "Proceed to checkout".
	if rest := afterAffirmative(ws); len(rest) > 0 && (commitVerbs[rest[0]] || startsWithPhrase(rest, commitPhrases)) {
		return true
	}
	// "Slide to pay", "Swipe to confirm", "Tap to send".
	if len(ws) >= 3 && slideVerbs[ws[0]] && (ws[1] == "to" || ws[1] == "pour" || ws[1] == "para" || ws[1] == "zum") &&
		(commitVerbs[ws[2]] || startsWithPhrase(ws[2:], commitPhrases)) {
		return true
	}
	return false
}

// isAffirmative reports whether a label confirms a dialog: OK, Yes, 确定.
func isAffirmative(label string) bool {
	if hasCJK(label) {
		core := cjkCore(label)
		for _, a := range cjkAffirmatives {
			if core == a {
				return true
			}
		}
		return false
	}
	ws := labelWords(label)
	return len(ws) >= 1 && len(ws) <= 2 && affirmativeWords[ws[0]]
}

// mentionsCommit reports whether a sentence talks about a commit: it has a
// commit verb anywhere, as in "Delete this message?".
func mentionsCommit(text string) bool {
	if hasCJK(text) {
		core := cjkCore(text)
		for _, p := range cjkCommitPrefixes {
			if strings.Contains(core, p) {
				return true
			}
		}
	}
	ws := labelWords(text)
	for i := range ws {
		if commitVerbs[ws[i]] || startsWithPhrase(ws[i:], commitPhrases) {
			return true
		}
	}
	return false
}

// movesMoney reports whether a commit's label moves money by itself: it
// pays, buys, sells, swaps, trades, lends, borrows or moves money in or out
// ("Sell all", "Confirm swap", "立即还款"), with or without an amount.
func movesMoney(label string) bool {
	if hasCJK(label) && containsAny(cjkCore(label), cjkMoneyKeywords) {
		return true
	}
	ws := labelWords(label)
	return anyWord(ws, moneyWords) || containsPhrase(ws, moneyPhrases)
}

// ocrParts splits a line that OCR read into what a tap on it may have
// meant: the whole line, and, when the line is CJK or short, each piece of
// it, since OCR puts the buttons of one row on one line ("还款 分期还款
// 去分期", "Cancel Delete"). A long line is a sentence, and a commit verb
// inside it no button.
func ocrParts(text string) []string {
	parts := []string{text}
	fields := strings.Fields(text)
	if len(fields) > 1 && (hasCJK(text) || len(labelWords(text)) <= 4) {
		parts = append(parts, fields...)
	}
	return parts
}

func isQuestion(s string) bool {
	s = strings.TrimSpace(s)
	return strings.ContainsAny(s, "?？") || strings.HasSuffix(s, "吗") || strings.HasSuffix(s, "嗎") ||
		strings.HasSuffix(s, "か") || strings.HasSuffix(s, "까")
}

// screenAsksCommit reports whether the screen shows a confirmation about a
// commit: a dialog event, or a question in the element list, that mentions
// one. The target itself does not count.
func screenAsksCommit(s *screen.Screen, target *screen.Element) bool {
	if s == nil {
		return false
	}
	for _, ev := range s.Events {
		if ev.Kind == screen.EventDialog && mentionsCommit(ev.Text) {
			return true
		}
	}
	for i := range s.Elements {
		e := &s.Elements[i]
		if target != nil && e.Ref == target.Ref && e.Label == target.Label && e.Bounds == target.Bounds {
			continue
		}
		if isQuestion(e.Label) && mentionsCommit(e.Label) {
			return true
		}
	}
	return false
}

func isInstallLabel(label string) bool {
	if hasCJK(label) {
		core := cjkCore(label)
		for _, all := range []string{"全部", "すべて", "모두"} {
			core = strings.TrimPrefix(core, all)
		}
		return startsAction(core, cjkInstallPrefixes)
	}
	ws := labelWords(label)
	if len(ws) == 0 {
		// A price alone, such as "$4.99", buys an app in a store.
		return hasCurrency(label)
	}
	rest := afterAffirmative(ws)
	return len(ws) <= maxCommitWords && (installVerbs[ws[0]] || len(rest) > 0 && installVerbs[rest[0]])
}

func isCallTarget(e *screen.Element) bool {
	if e == nil {
		return false
	}
	id := strings.ToLower(e.ID)
	for _, s := range []string{"call_button", "callbutton", "call_action", "dial_button", "dialbutton",
		"dialpad_floating_action_button", "voice_call", "video_call", "start_call", "make_call"} {
		if strings.Contains(id, s) {
			return true
		}
	}
	label := e.Label
	if hasCJK(label) {
		return startsAction(cjkCore(label), cjkCallPrefixes)
	}
	ws := labelWords(label)
	if len(ws) == 0 || len(ws) > maxCommitWords {
		return false
	}
	rest := afterAffirmative(ws)
	return callWords[ws[0]] || startsWithPhrase(ws, callPhrases) ||
		len(rest) > 0 && (callWords[rest[0]] || startsWithPhrase(rest, callPhrases))
}

func isSettingLabel(label string) bool {
	ws := labelWords(label)
	return len(ws) >= 1 && len(ws) <= maxCommitWords && settingVerbs[ws[0]]
}

// cryptoTickers are coins and stable coins whose amounts count as money,
// as a wallet shows them: "0.5 ETH", "1,200 USDC".
const cryptoTickers = `BTC|ETH|USDT|USDC|USDE|DAI|BNB|SOL|XRP|ADA|DOGE|TRX|TON|AVAX|DOT|MATIC|POL|LTC|BCH|SUI|APT|ARB|OP|ENA|WBTC|WETH|STETH|EURC|FDUSD|PYUSD|SATS`

var currencyRe = regexp.MustCompile(
	`(?:US\$|HK\$|NT\$|A\$|C\$|S\$|R\$|\$|€|£|¥|￥|₩|₹|₽|₺|₫|฿|₱|₪|CHF|USD|EUR|GBP|CNY|RMB|JPY|KRW|HKD|TWD|INR|RUB|AUD|CAD|SGD|BRL|MXN)\s?\d` +
		`|\d(?:[\d.,\s]*\d)?\s?(?:€|元|円|원|₽|zł|kr|Kč|руб|USD|EUR|GBP|CNY|RMB|JPY|KRW|HKD|TWD|INR|RUB|AUD|CAD|SGD|BRL|MXN)` +
		`|\b(?:` + cryptoTickers + `)\s?\d|\d(?:[\d.,\s]*\d)?\s?(?:` + cryptoTickers + `)\b`)

// hasCurrency reports whether s shows an amount of money.
func hasCurrency(s string) bool { return currencyRe.MatchString(s) }

func screenHasCurrency(s *screen.Screen) bool {
	if s == nil {
		return false
	}
	for _, e := range s.Elements {
		if hasCurrency(e.Label) {
			return true
		}
	}
	return false
}

// sendWords are labels of a chat's send button, alone: a Latin label of
// one of these words, or a CJK label of one of cjkSendLabels.
var sendWords = words("send", "enviar", "envoyer", "senden", "absenden", "invia", "inviare", "отправить")

// sendPhrases are such labels that name the message too (GitHub issue #450).
var sendPhrases = phrases("send message", "send a message", "send reply", "enviar mensaje", "enviar mensagem",
	"envoyer le message", "envoyer un message", "nachricht senden", "invia messaggio", "отправить сообщение")

var cjkSendLabels = []string{"发送", "傳送", "發送", "送信", "보내기", "전송",
	"发送消息", "发送信息", "傳送訊息", "發送訊息", "メッセージを送信", "메시지 보내기", "메시지보내기", "메시지 전송", "메시지전송"}

// isSendLabel reports whether a label says only to send, or to send a
// message, in any supported language: "Send", "Send message", "发送",
// "送信". "Send money", "发送红包", "Send message $20" say more, and are not.
func isSendLabel(label string) bool {
	if hasCJK(label) {
		if strings.ContainsFunc(label, unicode.IsDigit) {
			return false // an amount, perhaps, which cjkCore drops
		}
		core := cjkCore(label)
		for _, l := range cjkSendLabels {
			if core == l {
				return true
			}
		}
		return false
	}
	ws := tokenize(label)
	if len(ws) == 1 {
		return sendWords[ws[0]]
	}
	for _, p := range sendPhrases {
		if len(ws) == len(p) && equalWords(ws, p) {
			return true
		}
	}
	return false
}

// signOutPhrases and cjkSignOutLabels are labels that only sign out.
// "Sign off" (approve) and 注销 (also: delete the account) may mean more.
var signOutPhrases = phrases("sign out", "log out", "logout", "se déconnecter", "cerrar sesión",
	"esci dall'account", "выйти из аккаунта")

var cjkSignOutLabels = []string{"退出登录", "登出", "ログアウト", "ログアウトする", "로그아웃", "로그아웃하기"}

// isSignOutLabel reports whether a label says only to sign out, which moves
// no money: an amount elsewhere on the screen does not make the tap a
// payment (GitHub issue #409). It stays a commit. "Sign out and pay" says
// more, and is none.
func isSignOutLabel(label string) bool {
	if hasCJK(label) {
		return contains(cjkSignOutLabels, cjkCore(label))
	}
	ws := tokenize(label)
	for _, p := range signOutPhrases {
		if len(ws) == len(p) && equalWords(ws, p) {
			return true
		}
	}
	return false
}

// bareNumberRe matches a field's text that is a number alone, as a
// wallet's amount field holds it ("0.5", "1,200").
var bareNumberRe = regexp.MustCompile(`^[\s+\-]*\d[\d.,\s]*$`)

// sendsChatMessage reports whether tapping t sends what a chat's composer
// beside it holds, so that an amount elsewhere on the screen, as prices in
// the chat's history, does not make the tap a payment (GitHub issue #132).
// It stays a commit, which the person's rules for sending messages judge.
//
// It takes all of: a label that says only to send (isSendLabel); an app
// outside the finance and store categories; exactly one text field on the
// screen that is not a search box, the composer, which is no password or
// code field and sits on the button's row (sameRow); no text field, search
// boxes included, that holds or is named by an amount or holds a number
// alone; and no amount beside the button, on its row. It does not hold
// without bounds for the button and the field. A wallet's "Send" below its
// amount field, or on a confirmation page without a field, stays a payment.
// When unsure, the tap is a payment.
func sendsChatMessage(t *screen.Element, s *screen.Screen, cats []string) bool {
	if t == nil || s == nil || t.Bounds.Empty() || !isSendLabel(t.Label) ||
		contains(cats, CatFinance) || contains(cats, CatStores) {
		return false
	}
	composer := false
	for i := range s.Elements {
		e := &s.Elements[i]
		if !isInput(e) {
			if y := e.Bounds.Center().Y; hasCurrency(e.Label) && !e.Bounds.Empty() && y >= t.Bounds.Y && y < t.Bounds.Y+t.Bounds.H {
				return false // a price beside the button: what sending costs
			}
			continue
		}
		if hasCurrency(e.Label) || hasCurrency(e.Content) || bareNumberRe.MatchString(e.Content) {
			return false
		}
		if IsSearchField(e) {
			continue
		}
		if composer || IsCredentialField(e) || e.Bounds.Empty() || !sameRow(e.Bounds, t.Bounds) {
			return false
		}
		composer = true
	}
	return composer
}

// sameRow reports whether a text field and a button sit on one row: their
// vertical extents overlap, or are apart by at most half the button's
// height, as a send button just below a composer's text inside one box.
func sameRow(field, button screen.Rect) bool {
	gap := button.H / 2
	return field.Y < button.Y+button.H+gap && button.Y < field.Y+field.H+gap
}

var domainRe = regexp.MustCompile(`(?i)^(?:[a-z0-9-]+\.)+[a-z]{2,}(?:[/?#]\S*)?$`)

// looksLikeURL reports whether a link label is a web address.
func looksLikeURL(s string) bool {
	s = strings.TrimSpace(s)
	l := strings.ToLower(s)
	if strings.Contains(l, "://") || strings.HasPrefix(l, "www.") {
		return true
	}
	return !strings.ContainsAny(s, " \t") && domainRe.MatchString(s)
}

// IsSearchField reports whether an input is a search box: its name says
// that search is what it is for (namesSearch), or its resource id names
// search (idNamesSearch). Its name is fieldName: its label, or its
// placeholder once it holds text, but not the text typed into it. What
// someone typed says nothing about the field: a chat's compose field that
// holds "Did you find it?" stays one, whose Enter sends the message, and a
// search box that only its placeholder names stays one once the agent has
// typed into it (GitHub issue #269). Nor does a search word elsewhere in
// its name: "Message #find-a-job", a channel's compose field, sends.
func IsSearchField(e *screen.Element) bool {
	if e == nil {
		return false
	}
	return namesSearch(fieldName(e)) || idNamesSearch(e.ID)
}

// mentionRe matches a channel or someone a name mentions, up to the next
// space: "#find-a-job", "@sam".
var mentionRe = regexp.MustCompile(`[#＃@＠]\S*`)

// namesSearch reports whether a field's name says that search is what the
// field is for: a search word where the name's language puts what a field
// does, once the channels and people it mentions are left out (mentionRe).
// That is:
//
//   - first: "Search", "Search messages", "Find in conversation", "Buscar",
//     "搜索本地或网络结果", "검색어를 입력하세요";
//   - last, in Japanese and Korean: "YouTube を検索", "채팅방 검색";
//   - in Chinese, last after 在 ("在微信中搜索"), or anywhere after a
//     prompt to type ("请输入搜索内容", "输入关键词搜索"). Elsewhere it may
//     end the name of a group a compose field sends to ("发送给 专利检索").
//
// A search word anywhere else does not count: in the channel or person a
// compose field names ("Message #search-team", "Message Findlay Smith"),
// or in a field that does more than search ("Ask Meta AI or Search"). Enter
// in such a field asks once more, which costs less than a message sent
// without asking.
func namesSearch(name string) bool {
	name = strings.TrimSpace(mentionRe.ReplaceAllString(name, " "))
	if name == "" {
		return false
	}
	if isSearchLabel(name) {
		return true
	}
	if ws := tokenize(name); len(ws) > 0 && searchWords[ws[0]] {
		return true
	}
	if !hasCJK(name) {
		return false
	}
	core := cjkCore(name)
	if hasPrefixAny(core, cjkSearchWords) || hasSuffixAny(core, []string{"検索", "검색"}) ||
		(strings.HasPrefix(core, "在") && hasSuffixAny(core, cjkSearchWords)) {
		return true
	}
	for _, p := range cjkTypePrompts {
		if rest, ok := strings.CutPrefix(core, p); ok && containsAny(rest, cjkSearchWords) {
			return true
		}
	}
	return false
}

// idNamesSearch reports whether a field's resource id or identifier names
// search: one of its words (identifierWords) is a search word ("query",
// "search_src_text"), or has "search" in it ("searchbox", "edtsearch") and
// is no "research". An Android id's package, before ":id/", names the app
// and not the field: in "com.google.android.googlequicksearchbox" every
// field would be a search box.
func idNamesSearch(id string) bool {
	if _, after, ok := strings.Cut(id, ":id/"); ok {
		id = after
	}
	for _, w := range identifierWords(id) {
		if searchWords[w] || (strings.Contains(w, "search") && !strings.Contains(w, "research")) {
			return true
		}
	}
	return false
}

// IsSearchBox reports whether a text field typed into is a search box:
// target, the field, reads as one (IsSearchField) or sits where a search
// box does (searchBoxByPlace), or, when the screen shows no field with
// focus (target nil), the field is one the app draws itself and the
// screen shows a search box at its top (impliedSearchBox). It decides
// where read-only may type, not whether Enter sends: Enter in a box known
// only by its place or its drawn placeholder still sends (see detect's
// OpType).
func IsSearchBox(target *screen.Element, s *screen.Screen) bool {
	if target != nil {
		return IsSearchField(target) || searchBoxByPlace(target, s)
	}
	return impliedSearchBox(s)
}

// searchBoxByPlace reports whether target, a text field that does not
// name itself a search box, is one by where it sits. Pinduoduo's search
// box shows only a suggested term ("羽绒服女冬季") in place of a hint, and
// its resource id says nothing (GitHub issue #156). It takes all of:
//
//   - target is a text field, no password or code field, and holds no
//     amount;
//   - it is the only text field on the screen, search boxes aside: forms
//     (an address, a payment, a sign-in) have more than one;
//   - it is one line high and sits in the top quarter of the screen, where
//     apps put their search box; a chat's or a comment's compose field
//     sits at the bottom, above the keyboard;
//   - on its row, and not inside it, a "Search" button or text ("搜索",
//     "検索"), a button whose resource id names search (a magnifier icon),
//     or a button that says only that it closes search ("Close search",
//     "关闭搜索", "検索を閉じる"; closesSearch); or, anywhere on the screen,
//     a text that is all of a search page's heading: "历史搜索", "Recent
//     searches", "Recent mail searches" (isSearchHeading); or, in the
//     field, a text that reads as a search box's name: its placeholder,
//     which the app draws on its own (isSearchPlaceholder). Proton Mail's
//     search box names nothing; "Close search" beside it and "Recent mail
//     searches" below say what it is (GitHub issue #281).
//
// A "Send" or "Post" button beside a field at the top does not count, nor
// does a bare "Close" or "Cancel", nor do search words in a message's text
// ("I cleared my recent mail searches").
func searchBoxByPlace(target *screen.Element, s *screen.Screen) bool {
	if target == nil || s == nil || s.Height <= 0 || target.Bounds.Empty() || !isInput(target) ||
		IsCredentialField(target) || hasCurrency(target.Label) || hasCurrency(target.Content) {
		return false
	}
	b := target.Bounds
	if b.Center().Y >= s.Height/4 || b.H*searchBoxMaxHeight > s.Height {
		return false
	}
	signal := false
	for i := range s.Elements {
		e := &s.Elements[i]
		if isInput(e) {
			if sameElement(e, target) || IsSearchField(e) {
				continue
			}
			return false
		}
		if e.Bounds.Empty() || sameElement(e, target) {
			continue
		}
		if isSearchHeading(e.Label) ||
			sameRow(b, e.Bounds) && !overlaps(b, e.Bounds) && (isSearchButton(e) || closesSearch(e)) ||
			isSearchPlaceholder(b, e) {
			signal = true
		}
	}
	return signal
}

// isSearchPlaceholder reports whether e, no text field, is the placeholder
// of the field at b that the app draws as a text of its own: a text that
// lies in the field and reads as a search box's name (IsSearchField).
// WeChat's search box on iPhone names nothing, and its placeholder,
// "搜索本地或网络结果", comes as a text over it (GitHub issue #269). A
// button or link in a field is no placeholder.
func isSearchPlaceholder(b screen.Rect, e *screen.Element) bool {
	return e.Role != screen.RoleButton && e.Role != screen.RoleLink &&
		b.Contains(e.Bounds.Center()) && IsSearchField(e)
}

// searchBoxMaxHeight bounds a one-line field: at most an eighth of the
// screen's height.
const searchBoxMaxHeight = 8

// sameElement reports whether e is target, read from the same screen.
func sameElement(e, target *screen.Element) bool {
	if e.Ref != 0 && e.Ref == target.Ref {
		return true
	}
	return e.Bounds == target.Bounds && e.Role == target.Role && e.Label == target.Label
}

// overlaps reports whether two rectangles share any area: a button inside
// the field (a clear button) is not one beside it.
func overlaps(a, b screen.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

var cjkSearchLabels = []string{"搜索", "搜尋", "搜", "搜一搜", "检索", "検索", "검색"}

var searchLabelWords = words("search", "find", "buscar", "rechercher", "suchen", "pesquisar", "cerca", "cercare",
	"поиск", "найти", "искать")

// searchHeadings head a search page's history and suggestions. English
// ones such as "Recent searches" follow searchHeadingStarts instead.
var searchHeadings = []string{
	"历史搜索", "搜索历史", "最近搜索", "搜索发现", "热门搜索", "大家都在搜", "猜你想搜",
	"歷史搜尋", "搜尋紀錄", "最近搜尋", "熱門搜尋", "検索履歴", "最近の検索", "最近検索した項目", "최근 검색어",
	"search history", "recent search",
}

// searchHeadingStarts start an English heading of a search page's history
// or suggestions that ends in "searches", with at most maxHeadingTopic
// words between that say what was searched (isSearchHeading): "Recent
// searches", "Recent mail searches" (Proton Mail's, GitHub issue #281),
// "Trending video searches".
var searchHeadingStarts = words("recent", "popular", "trending", "previous")

// maxHeadingTopic bounds the words between one of searchHeadingStarts and
// "searches" in a heading.
const maxHeadingTopic = 2

// closeSearchPhrases and cjkCloseSearchLabels are labels of a button that
// closes search and says nothing more (closesSearch), in the languages of
// searchLabelWords and cjkSearchLabels.
var closeSearchPhrases = phrases(
	"close search", "exit search", "cancel search",
	"cerrar búsqueda", "cancelar búsqueda", "salir de la búsqueda",
	"fermer la recherche", "annuler la recherche", "quitter la recherche",
	"suche schließen", "suche beenden", "suche abbrechen",
	"fechar pesquisa", "cancelar pesquisa", "sair da pesquisa",
	"chiudi ricerca", "annulla ricerca", "esci dalla ricerca",
	"закрыть поиск", "отменить поиск", "выйти из поиска",
)

var cjkCloseSearchLabels = []string{
	"关闭搜索", "取消搜索", "退出搜索", "關閉搜尋", "關閉搜索", "取消搜尋", "退出搜尋",
	"検索を閉じる", "検索をキャンセル", "検索を終了", "검색 닫기", "검색 취소", "검색 종료",
}

// isSearchButton reports whether e, on a text field's row, searches: its
// label says only "search" ("搜索", "Search"), or it is a button or image
// without text of its own whose resource id names search (a magnifier).
func isSearchButton(e *screen.Element) bool {
	if isSearchLabel(e.Label) {
		return true
	}
	if e.Role != screen.RoleButton && e.Role != screen.RoleImage {
		return false
	}
	id := e.ID
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if id == "" || (e.Label != "" && e.Label != id) {
		return false
	}
	for _, w := range identifierWords(id) {
		if searchLabelWords[strings.ToLower(w)] {
			return true
		}
	}
	return false
}

// isSearchLabel reports whether a label says only "search", in any
// supported language. "搜索聊天记录" or "Search history" say more.
func isSearchLabel(label string) bool {
	if hasCJK(label) {
		core := cjkCore(label)
		for _, l := range cjkSearchLabels {
			if core == l {
				return true
			}
		}
		return false
	}
	ws := tokenize(label)
	return len(ws) == 1 && searchLabelWords[ws[0]]
}

// isSearchHeading reports whether a label is all of a search page's
// heading: one of searchHeadings, or one of searchHeadingStarts, at most
// maxHeadingTopic words and "searches" ("Recent mail searches"). A text
// that says more, as a message does ("I cleared my recent mail searches"),
// is none.
func isSearchHeading(label string) bool {
	l := strings.ToLower(strings.TrimSpace(label))
	if hasCJK(l) {
		l = cjkCore(l)
	}
	for _, h := range searchHeadings {
		if hasCJK(h) {
			h = cjkCore(h)
		}
		if l == h {
			return true
		}
	}
	ws := tokenize(label)
	return len(ws) >= 2 && len(ws) <= maxHeadingTopic+2 && searchHeadingStarts[ws[0]] && ws[len(ws)-1] == "searches"
}

// closesSearch reports whether e, a button or an icon, closes search and
// says nothing more: "Close search", "Exit search", "Cancel search",
// "关闭搜索", "検索を閉じる". A text that says so is no button, and a bare
// "Close" or "Cancel" may close anything.
func closesSearch(e *screen.Element) bool {
	if e.Role != screen.RoleButton && e.Role != screen.RoleImage {
		return false
	}
	if hasCJK(e.Label) {
		core := cjkCore(e.Label)
		for _, l := range cjkCloseSearchLabels {
			if core == cjkCore(l) {
				return true
			}
		}
		return false
	}
	ws := tokenize(e.Label)
	for _, p := range closeSearchPhrases {
		if len(p) == len(ws) && equalWords(ws, p) {
			return true
		}
	}
	return false
}

// impliedSearchBox reports whether the field that has focus, which s does
// not show, is most likely the app's search box. Apps that draw their own
// text field read as no field at all: Xianyu's search box, empty, is only
// the text of its placeholder, "搜索宝贝/帖子/用户" (GitHub issue #76). It
// takes all of: the keyboard up, so something takes text; no element that
// reads as a text field, which could be the one with focus; and a search
// box's placeholder or label, not a button, in the top quarter of the
// screen, where apps put their search box. A chat's own compose field at
// the bottom with a search button at the top does not count.
func impliedSearchBox(s *screen.Screen) bool {
	if s == nil || !s.Keyboard || s.Height <= 0 {
		return false
	}
	found := false
	for i := range s.Elements {
		e := &s.Elements[i]
		if e.Role == screen.RoleInput || e.Has(screen.StateEditable) || e.Has(screen.StateFocused) {
			return false
		}
		if e.Role == screen.RoleButton || e.Role == screen.RoleLink || e.Bounds.Empty() {
			continue
		}
		if c := e.Bounds.Center(); c.Y < s.Height/4 && IsSearchField(e) {
			found = true
		}
	}
	return found
}

// IsCredentialField reports whether typing into e would hand a password or a
// one-time code to the agent.
//
// The field's name (fieldName) counts as people read it: a code word
// anywhere in it. The identifier, which agents do not see, counts by whole
// words (see identifierWords), since apps join words there: a note's body
// named "footprintTextView" or "barcodeNotes" must not turn into a code
// field for the "otp" or "code" inside a longer word (GitHub issue #47). A
// password word counts anywhere in both.
func IsCredentialField(e *screen.Element) bool {
	return CredentialSign(e) != ""
}

// What made a field a credential field (CredentialSign): the system's
// mark, its name, or its identifier, which agents do not see.
const (
	SignSecure = "secure"
	SignName   = "name"
	SignID     = "identifier"
)

// CredentialSign returns what makes e a credential field (SignSecure,
// SignName or SignID), or "" when it is none. It says which, never the
// word, so that a refusal can tell a person why without the field's text.
func CredentialSign(e *screen.Element) string {
	if e == nil {
		return ""
	}
	if e.Has(screen.StatePassword) {
		return SignSecure
	}
	label, id := strings.ToLower(fieldName(e)), strings.ToLower(e.ID)
	if containsAny(label, passwordWords) {
		return SignName
	}
	if containsAny(id, passwordWords) {
		return SignID
	}
	idw := identifierWords(e.ID)
	if containsAny(label, otpNegatives) || idHasAny(id, idw, otpNegatives) {
		return ""
	}
	if containsAny(label, otpWords) || anyWord(tokenize(label), otpTokens) {
		return SignName
	}
	if idHasAny(id, idw, otpWords) || anyWord(idw, otpTokens) {
		return SignID
	}
	for _, w := range idw {
		if isIDCodeWord(w) {
			return SignID
		}
	}
	return ""
}

// fieldName is what a text field is called: its label without the text
// typed into it (screen.Element.Content), or its hint where the text is all
// of the label (Android), and without an identifier that stands in for a
// missing label, which counts as an identifier instead.
// What someone wrote says nothing about what the field is for: a message
// that mentions "the code review", or an address bar showing a page about
// codes, is no code field (GitHub issue #67).
func fieldName(e *screen.Element) string {
	name := e.Label
	if c := e.Content; c != "" {
		if name == c {
			// A hint that is the field's text is no name either: a driver
			// that falls back to the description may get the text there.
			if name = e.Hint; name == c {
				name = ""
			}
		} else if n, ok := strings.CutSuffix(name, ", "+c); ok {
			name = n
		}
	}
	// A name runs a line or two. Longer, it is what the field holds, as an
	// editor on iOS that labels itself with its text shows it: a 42,000
	// character configuration that had a passcode key in it was taken for
	// a passcode field (GitHub issue #67, Quantumult X on iOS 27.3).
	if !isName(name) {
		if name = e.Hint; !isName(name) {
			name = ""
		}
	}
	// Android drivers label an unnamed field by the end of its resource id
	// ("com.app:id/footprint_text" gives "footprint_text"), iOS by its
	// identifier.
	if id := e.ID; name != "" && id != "" && (name == id || strings.HasSuffix(id, "/"+name)) {
		name = ""
	}
	return name
}

// The longest field name: a line or two, such as "Enter the 6-digit
// verification code we sent to your phone number ending in 1234".
const (
	maxNameLines = 2
	maxNameRunes = 120
)

// isName reports whether a field's label is short enough to be its name.
func isName(s string) bool {
	return strings.Count(s, "\n") < maxNameLines && utf8.RuneCountInString(s) <= maxNameRunes
}

// identifierWords splits an identifier into lower-case words: at anything
// but letters and digits, between letters and digits, and where camelCase
// starts a word. "OTPCodeField" gives otp, code, field; "et_verify_code2"
// gives et, verify, code, 2.
func identifierWords(id string) []string {
	var out []string
	var w []rune
	flush := func() {
		if len(w) > 0 {
			out = append(out, string(w))
			w = w[:0]
		}
	}
	rs := []rune(id)
	for i, r := range rs {
		letter := unicode.IsLetter(r) || unicode.Is(unicode.Mn, r)
		if !letter && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if i > 0 && len(w) > 0 {
			prev := rs[i-1]
			switch {
			case unicode.IsDigit(r) != unicode.IsDigit(prev):
				flush()
			case unicode.IsUpper(r) && unicode.IsLower(prev):
				flush()
			case unicode.IsUpper(r) && unicode.IsUpper(prev) && i+1 < len(rs) && unicode.IsLower(rs[i+1]):
				// The last capital of an acronym starts the next word:
				// "OTPCode".
				flush()
			}
		}
		w = append(w, unicode.ToLower(r))
	}
	flush()
	return out
}

// idHasAny reports whether an identifier holds one of the phrases: as
// whole words of idw, or, for CJK phrases, which have no word breaks,
// anywhere in the lower-cased identifier id.
func idHasAny(id string, idw []string, phrases []string) bool {
	if len(idw) == 0 {
		return false
	}
	joined := " " + strings.Join(idw, " ") + " "
	for _, p := range phrases {
		if hasCJK(p) {
			if strings.Contains(id, strings.ReplaceAll(p, " ", "")) {
				return true
			}
			continue
		}
		if pw := identifierWords(p); len(pw) > 0 && strings.Contains(joined, " "+strings.Join(pw, " ")+" ") {
			return true
		}
	}
	return false
}

// isIDCodeWord reports whether an identifier word written without breaks
// names a code field: "otpinput", "verifycode", "etsmscode", "vcode". A
// word that only ends in "code" ("barcode", "unicode", "zipcode") does not.
func isIDCodeWord(w string) bool {
	if strings.HasPrefix(w, "otp") || strings.HasPrefix(w, "verify") || strings.HasPrefix(w, "verification") {
		return true
	}
	q, ok := strings.CutSuffix(w, "code")
	if !ok || q == "" {
		return false
	}
	if q == "v" || strings.Contains(q, "verif") {
		return true
	}
	for _, k := range idCodeQualifiers {
		if strings.HasSuffix(q, k) {
			return true
		}
	}
	return false
}

// keyPress returns the tap that a key or typed text comes to when a button
// has the focus instead of a text field: Android presses the focused button
// on Enter and on a space, which typing without a field sends as keys. It
// reports false for anything else.
func (in Input) keyPress() (Input, bool) {
	if in.Target == nil || isInput(in.Target) {
		return in, false
	}
	switch {
	case in.Op == OpKey && in.Key == "enter":
	case in.Op == OpType && (in.Submit || strings.ContainsAny(in.Text, " \n\r")):
	default:
		return in, false
	}
	in.Op = OpTap
	return in, true
}

func isInput(e *screen.Element) bool {
	return e != nil && (e.Role == screen.RoleInput || e.Has(screen.StateEditable))
}

// MovesMoney reports whether an element says by itself that it moves money:
// Pay or Buy, or a commit with an amount in its label.
func MovesMoney(e *screen.Element) bool {
	if e == nil {
		return false
	}
	commit, money := commitParts(e)
	return money || isMoneyIcon(e) || commit && hasCurrency(e.Label)
}

// commitParts reports whether an element's label commits, and whether
// that commit moves money by itself. Text that only OCR read is judged by
// its pieces too (ocrParts).
func commitParts(t *screen.Element) (commit, money bool) {
	parts := []string{t.Label}
	if t.Source == screen.SourceOCR {
		parts = ocrParts(t.Label)
	}
	for _, p := range parts {
		if isCommitLabel(p) {
			commit = true
			money = money || movesMoney(p)
		}
	}
	return commit, money
}

// detect returns the policy kinds of an action.
func detect(in Input, cats []string) []Kind {
	var kinds []Kind
	add := func(k Kind) {
		for _, x := range kinds {
			if x == k {
				return
			}
		}
		kinds = append(kinds, k)
	}
	has := func(c string) bool {
		for _, x := range cats {
			if x == c {
				return true
			}
		}
		return false
	}
	t := in.Target
	label := ""
	if t != nil {
		label = t.Label
	}
	switch in.Op {
	case OpTap:
		// A tab only moves between pages, whatever it is called ("Trade",
		// "Swap" in an exchange's tab bar).
		if t == nil || isInput(t) || t.Role == screen.RoleList || t.Role == screen.RoleTab {
			break
		}
		// A long press on the home screen or in system UI opens a menu
		// (an icon's, to rearrange or remove it; a notification's) and
		// presses nothing: a "PayPal" or "支付宝" icon is no payment.
		if in.LongPress && has(CatSystem) {
			break
		}
		commit, money := commitParts(t)
		if commit || (isAffirmative(label) && screenAsksCommit(in.Screen, t)) || isCommitIcon(t) {
			add(Commit)
		}
		if has(CatStores) && (isInstallLabel(label) || isAffirmative(label) || isInstallIcon(t)) {
			add(InstallApp)
		}
		if isCallTarget(t) {
			add(Call)
		}
		if t.Role == screen.RoleLink && looksLikeURL(label) && !has(CatBrowsers) {
			add(OpenURL)
		}
		if has(CatSettings) && (t.Role == screen.RoleSwitch || t.Role == screen.RoleCheckbox || isSettingLabel(label)) {
			add(ChangeSetting)
		}
		// A payment: a commit that moves money by itself, or any commit on
		// a screen that shows an amount, but for signing out and a chat's
		// send button, whose message an amount in the chat's history does
		// not make one.
		if (hasKind(kinds, Commit) || hasKind(kinds, InstallApp)) &&
			(money || isMoneyIcon(t) || hasCurrency(label) ||
				(screenHasCurrency(in.Screen) && (hasKind(kinds, InstallApp) || !isSignOutLabel(label) && !sendsChatMessage(t, in.Screen, cats)))) {
			add(Payment)
		}
	case OpSwipe:
		// Sliders such as "Slide to pay", also by their id ("slide_to_pay").
		// Only a slider commits by a swipe: a swipe that starts on anything
		// else, a list or a button in it ("删除订单" in an order list),
		// scrolls.
		if t != nil && slidesAlong(t, in.Move) {
			if commit, money := commitParts(t); commit || isCommitIcon(t) {
				add(Commit)
				if money || isMoneyIcon(t) || hasCurrency(label) || screenHasCurrency(in.Screen) {
					add(Payment)
				}
			}
		}
		// The phone may take it for a tap: whatever a tap there does.
		if in.mayTap() {
			tap := in
			tap.Op = OpTap
			for _, k := range detect(tap, cats) {
				add(k)
			}
		}
	case OpType:
		// A line break may press Enter, which sends in many chat apps. Only
		// a field that names itself a search box (IsSearchField) sends
		// nothing. One known as a search box only by where it sits or by the
		// placeholder drawn over it (searchBoxByPlace, isSearchPlaceholder:
		// WeChat's search on iPhone) still sends, though read-only may type
		// into it (IsSearchBox): else a chat's compose field with a text that
		// names search lying over it would send a message without asking.
		// Where sending asks, that costs one more question in such a box, and
		// read-only refuses Enter there; WeChat shows results as one types.
		submit := in.Submit || strings.ContainsAny(in.Text, "\n\r")
		if submit && (has(CatMessaging) || has(CatSocial)) && !IsSearchField(t) {
			add(SendMessage)
		}
	case OpKey:
		// Enter sends as a typed line break does, above.
		if in.Key == "enter" && (has(CatMessaging) || has(CatSocial)) && !IsSearchField(t) {
			add(SendMessage)
		}
	case OpLaunch:
		if in.LaunchURL {
			add(OpenURL)
			for _, k := range linkKinds(in.Link) {
				add(k)
			}
		}
	}
	return kinds
}

// slidesAlong reports whether a swipe that moves the finger by move,
// starting on t, may slide t as a slider. It may unless t scrolls, is a
// list, or the swipe scrolls across it: t is wider than it is tall, and
// the swipe moves along its width less than a third of what it moves up
// or down, as when an order list is scrolled from a button in a row
// ("删除订单"). A diagonal swipe on "Slide to pay" still drags its knob,
// and a sideways swipe on an element taller than it is wide may be a full
// swipe on a row's revealed "删除" action, so both may slide. An element
// without bounds, or a swipe without a known move, may be a slider.
func slidesAlong(t *screen.Element, move screen.Point) bool {
	if t.Has(screen.StateScrollable) || t.Role == screen.RoleList {
		return false
	}
	if t.Bounds.Empty() || (move.X == 0 && move.Y == 0) {
		return true
	}
	return !(t.Bounds.W > t.Bounds.H && 3*abs(move.X) < abs(move.Y))
}

// defaultWobble is how far, in pixels, a finger may move and still tap when
// the size of the screen is unknown.
const defaultWobble = 30

// mayTap reports whether the phone may take a swipe or drag for a tap on
// in.Target. Phones do so when the finger hardly moves: Android allows 8 dp
// and iOS about 10 points, both under 3% of a phone's width. They also press
// a button, where nothing scrolls, when the finger moves further but lets go
// on it. Something that scrolls, or covers a sixth of the screen or more (a
// page, a web view), is no such button: a longer move on it scrolls.
func (in Input) mayTap() bool {
	if in.Op != OpSwipe || in.Stroke == nil {
		return false
	}
	w, h := 0, 0
	if in.Screen != nil {
		w, h = in.Screen.Width, in.Screen.Height
	}
	wobble := defaultWobble
	if w > 0 && h > 0 {
		wobble = max(min(w, h)*3/100, 1)
	}
	from, to := in.Stroke.From, in.Stroke.To
	if abs(to.X-from.X) <= wobble && abs(to.Y-from.Y) <= wobble {
		return true
	}
	t := in.Target
	if t == nil || t.Has(screen.StateScrollable) || t.Role == screen.RoleList || (w > 0 && h > 0 && t.Bounds.W*t.Bounds.H*6 >= w*h) {
		return false
	}
	b := t.Bounds
	if t.Source == screen.SourceOCR {
		// The box hugs the letters; the button reaches about a line further.
		b = screen.Rect{X: b.X - b.H, Y: b.Y - b.H, W: b.W + 2*b.H, H: 3 * b.H}
	}
	return b.Contains(from) && b.Contains(to)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func hasKind(ks []Kind, k Kind) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}
