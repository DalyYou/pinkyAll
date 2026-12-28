package ios

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// hungFieldPhone is an app with one focused search field whose value never
// answers a read of its own (GitHub issue #310, SkinX), while remoteAXService
// reads the focused element and walks the app, the field's text among it.
// Its sessions answer in the phone's place (raxSession.answer); keys go to
// the field (Device.pressFn), and Command-V does nothing in it.
type hungFieldPhone struct {
	d   *Device
	log *bytes.Buffer

	mu        sync.Mutex
	hang      bool   // value reads get no answer
	nothing   bool   // nothing has focus
	value     string // the field's text
	selected  bool   // Command-A selected it
	sessions  int    // sessions made, the first one included
	valueAsks []int  // value reads, by session
	strokes   []keyStroke

	pasted     bool
	afterPaste func(walk int) (pid int, value string)
	walks      int
}

var (
	hungApp   = &axpObject{PID: 300, ID: 1, IsApp: true}
	hungField = &axpObject{PID: 300, ID: 2}
)

func newHungFieldPhone(hang bool) *hungFieldPhone {
	p := &hungFieldPhone{hang: hang, log: &bytes.Buffer{}}
	p.d = &Device{
		info:       driver.Info{ID: "phone", Connection: "wifi"},
		log:        slog.New(slog.NewTextHandler(p.log, nil)),
		done:       make(chan struct{}),
		l:          &link{},
		foreground: func(context.Context) []axApp { return nil },
		pressFn:    p.press,
		raxDialFn: func(context.Context, time.Duration) (*raxSession, error) {
			return p.session(), nil
		},
	}
	p.d.rax = p.session()
	return p
}

// session is a new remoteAXService session on the phone.
func (p *hungFieldPhone) session() *raxSession {
	p.mu.Lock()
	n := p.sessions
	p.sessions++
	p.valueAsks = append(p.valueAsks, 0)
	p.mu.Unlock()
	s := idleRAX()
	s.answer = func(r axpRequest) (*axpResponse, error) { return p.answer(n, r) }
	return s
}

func (p *hungFieldPhone) answer(session int, r axpRequest) (*axpResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ok := func(v any) (*axpResponse, error) { return &axpResponse{RequestType: r.Type, Result: v}, nil }
	app, field, value := hungApp, hungField, p.value
	pasted := p.afterPaste != nil && p.pasted
	if pasted {
		pid, v := p.afterPaste(p.walks)
		if pid == 0 {
			return ok(nil) // no frontmost app
		}
		a, f := *hungApp, *hungField
		a.PID, f.PID = pid, pid
		app, field, value = &a, &f, v
	}
	switch {
	case r.Type == axpReqFrontmostApp:
		return ok(app)
	case r.Type == axpReqAttribute && r.Attribute == axpAttrFocusedElement:
		if p.nothing {
			return ok(nil)
		}
		return ok(field)
	case r.Type == axpReqAttribute && r.Attribute == axpAttrValue:
		p.valueAsks[session]++
		if p.hang {
			return nil, errRAXTimeout
		}
		return ok(value)
	case r.Type == axpReqAttributes && r.Object.ID == app.ID:
		return ok(axpDict{axpAttrChildren: []any{field}})
	case r.Type == axpReqAttributes && r.Object.ID == field.ID:
		if pasted {
			p.walks++
		}
		return ok(axpDict{axpAttrLabel: "Search doctors", axpAttrValue: value, axpAttrIsElement: true})
	}
	return nil, fmt.Errorf("test: no answer to request %d, attribute %d", r.Type, r.Attribute)
}

// press is the field taking keys as a text field does, except Command-V.
func (p *hungFieldPhone) press(strokes []keyStroke) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range strokes {
		p.strokes = append(p.strokes, s)
		switch {
		case s.mod == keyLeftGUI && s.usage == keyA:
			p.selected = true
		case s.mod == keyLeftGUI && s.usage == keyV:
			p.pasted = true
		case s.mod == keyLeftGUI:
			// Ignore other shortcuts.
		case s.usage == keyBackspace:
			if r := []rune(p.value); p.selected {
				p.value = ""
			} else if len(r) > 0 {
				p.value = string(r[:len(r)-1])
			}
			p.selected = false
		case s.usage >= keyA && s.usage < keyA+26:
			if p.selected {
				p.value = ""
			}
			p.selected = false
			p.value += string(rune('a' + s.usage - keyA))
		}
	}
	return nil
}

func (p *hungFieldPhone) asks() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.valueAsks...)
}

// typeHere runs a Type call's steps after the keyboard went on (typeInto),
// with a paste that sends Command-V and watches the field as paste does,
// without the pasteboard.
func (p *hungFieldPhone) typeHere(t *testing.T, text string, opt driver.TypeOptions) (TypeStats, string, error) {
	t.Helper()
	d := p.d
	ctx := t.Context()
	st := TypeStats{Method: "paste", RAX: "ready", Before: "field", Refocus: "kept"}
	d.inputMu.Lock()
	tc := &typeCall{}
	d.typing = tc
	clear := func() error {
		if opt.Append {
			return nil
		}
		return d.pressKeys(ctx, []keyStroke{{usage: keyA, mod: keyLeftGUI}, {usage: keyBackspace}})
	}
	paste := func() error {
		field, before := d.focusedValue(ctx)
		if err := d.pressKeys(ctx, []keyStroke{{usage: keyV, mod: keyLeftGUI}}); err != nil {
			return err
		}
		st.Confirmed, _ = d.waitValueChange(ctx, field, before)
		return nil
	}
	note, err := d.typeInto(ctx, text, opt, nil, nil, clear, paste, &st)
	st.Value, st.Redials = tc.valueStat(), tc.redials
	d.typing = nil
	d.inputMu.Unlock()
	d.logType(st, err)
	return st, note, err
}

// strokesText writes strokes down: letters, ⌘A, ⌘V and ⌫.
func strokesText(ss []keyStroke) string {
	var b strings.Builder
	for _, s := range ss {
		switch {
		case s.mod == keyLeftGUI && s.usage == keyA:
			b.WriteString("⌘A ")
		case s.mod == keyLeftGUI && s.usage == keyV:
			b.WriteString("⌘V ")
		case s.usage == keyBackspace:
			b.WriteString("⌫ ")
		case s.usage >= keyA && s.usage < keyA+26:
			b.WriteRune(rune('a' + s.usage - keyA))
		default:
			fmt.Fprintf(&b, "<%#x> ", s.usage)
		}
	}
	return b.String()
}

// TestTypeValueHang (GitHub issue #310, third try in SkinX): the field's
// value read gets no answer and breaks the session. The call reads the
// value no more, connects to remoteAXService again, so the screen is
// compared and the keyboard probed, and types the text as keys after
// Command-A and Delete; what the app shows then has the text.
func TestTypeValueHang(t *testing.T) {
	p := newHungFieldPhone(true)
	st, note, err := p.typeHere(t, "acne", driver.TypeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Fallback != "keys" || st.Checked != "shown" || st.Confirmed {
		t.Errorf("stats %+v", st)
	}
	if note != "Pasting did not show in the field, so Pinky typed the text as keys instead." {
		t.Errorf("note %q", note)
	}
	// One value read, on the first session; none on the one connected again.
	if asks := p.asks(); len(asks) != 2 || asks[0] != 1 || asks[1] != 0 {
		t.Errorf("value reads by session %v, want [1 0]", asks)
	}
	if st.Value != "timeout" || st.Redials != 1 {
		t.Errorf("value %q, redials %d", st.Value, st.Redials)
	}
	// Clear, Command-V; then the probe "a" and its delete, Command-A and
	// Delete, and the text.
	if got, want := strokesText(p.strokes), "⌘A ⌫ ⌘V a⌫ ⌘A ⌫ acne"; got != want {
		t.Errorf("keys %q, want %q", got, want)
	}
	if p.value != "acne" {
		t.Errorf("the field reads %q", p.value)
	}
	line := p.log.String()
	for _, want := range []string{"fallback=keys", "value=timeout", "redials=1", "checked=shown"} {
		if !strings.Contains(line, want) {
			t.Errorf("log %q lacks %s", line, want)
		}
	}
	if strings.Contains(line, "acne") {
		t.Errorf("log %q has the text", line)
	}
}

// Without the hang nothing connects again and the value is read as ever;
// a session that broke otherwise is not connected again either.
func TestTypeRAXNoHang(t *testing.T) {
	p := newHungFieldPhone(false)
	p.d.typing = &typeCall{}
	if _, _, err := p.d.focusedField(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.d.focusedField(t.Context()); err != nil {
		t.Fatal(err)
	}
	if asks := p.asks(); len(asks) != 1 || asks[0] != 2 {
		t.Errorf("value reads %v", asks)
	}
	if got := p.d.typing.valueStat(); got != "ok" {
		t.Errorf("value %q", got)
	}
	p.d.rax.mu.Lock()
	p.d.rax.broken = true
	p.d.rax.mu.Unlock()
	if _, err := p.d.typeRAX(t.Context()); err == nil || p.d.typing.redials != 0 {
		t.Errorf("redialed after a break of another kind: %v, %d", err, p.d.typing.redials)
	}
}

// Outside a Type call, a hung value read changes nothing for the next.
func TestFieldValueOutsideType(t *testing.T) {
	p := newHungFieldPhone(true)
	if _, _, err := p.d.focusedField(t.Context()); !errors.Is(err, errRAXTimeout) {
		t.Fatalf("err %v", err)
	}
	if _, err := p.d.typeRAX(t.Context()); err == nil {
		t.Error("connected again outside a Type call")
	}
}

// After the hang, typeRAX connects again at most maxTypeRedials times, and
// the value is never asked again in the call.
func TestTypeRAXRedials(t *testing.T) {
	p := newHungFieldPhone(true)
	p.d.typing = &typeCall{}
	ctx := t.Context()
	if _, _, err := p.d.focusedField(ctx); !errors.Is(err, errRAXTimeout) {
		t.Fatalf("err %v", err)
	}
	for i := 1; i <= maxTypeRedials; i++ {
		rax, err := p.d.typeRAX(ctx)
		if err != nil || p.d.typing.redials != i {
			t.Fatalf("redial %d: %v, %d", i, err, p.d.typing.redials)
		}
		if el, _, err := p.d.focusedField(ctx); el != nil || !errors.Is(err, errValueHung) {
			t.Errorf("redial %d: focusedField %v, %v", i, el, err)
		}
		rax.mu.Lock()
		rax.broken = true // something else breaks it
		rax.mu.Unlock()
	}
	if _, err := p.d.typeRAX(ctx); err == nil {
		t.Error("connected again past maxTypeRedials")
	}
	asks := p.asks()
	for i, n := range asks[1:] {
		if n != 0 {
			t.Errorf("session %d asked the value %d times", i+1, n)
		}
	}
}

// After the hang, each step of the call that needs remoteAXService
// connects again: what the app shows, whether the keyboard can be probed,
// typing by keys (which probes it), and the field, without its value.
func TestTypeValueHangSteps(t *testing.T) {
	hung := func(t *testing.T) *hungFieldPhone {
		p := newHungFieldPhone(true)
		p.d.typing = &typeCall{}
		if _, _, err := p.d.focusedField(t.Context()); !errors.Is(err, errRAXTimeout) {
			t.Fatalf("err %v", err)
		}
		if p.d.rax.alive() {
			t.Fatal("the session lives on")
		}
		return p
	}
	t.Run("readShown", func(t *testing.T) {
		p := hung(t)
		p.value = "derm"
		if s, ok := p.d.readShown(t.Context()); !ok || s.showing("derm") != 1 {
			t.Errorf("readShown %v, %v", s, ok)
		}
		if p.d.typing.redials != 1 {
			t.Errorf("redials %d", p.d.typing.redials)
		}
	})
	t.Run("canProbeKeys", func(t *testing.T) {
		p := hung(t)
		if !p.d.canProbeKeys(t.Context()) || p.d.typing.redials != 1 {
			t.Errorf("redials %d", p.d.typing.redials)
		}
	})
	t.Run("typeKeys", func(t *testing.T) {
		p := hung(t)
		strokes, _ := asciiStrokes("acne")
		clear := func() error {
			return p.d.pressKeys(t.Context(), []keyStroke{{usage: keyA, mod: keyLeftGUI}, {usage: keyBackspace}})
		}
		var st TypeStats
		if err := p.d.typeKeys(t.Context(), strokes, clear, errPasteIgnored, &st); err != nil {
			t.Fatal(err)
		}
		// The probe first: the keyboard was checked.
		if got, want := strokesText(p.strokes), "a⌫ ⌘A ⌫ acne"; got != want {
			t.Errorf("keys %q, want %q", got, want)
		}
		if p.d.typing.redials != 1 {
			t.Errorf("redials %d", p.d.typing.redials)
		}
	})
	t.Run("focusedField", func(t *testing.T) {
		p := hung(t)
		if el, _, err := p.d.focusedField(t.Context()); el != nil || !errors.Is(err, errValueHung) {
			t.Errorf("focusedField %v, %v", el, err)
		}
		if el, _ := p.d.focusedValue(t.Context()); el != nil {
			t.Errorf("focusedValue %v", el)
		}
		if asks := p.asks(); len(asks) != 2 || asks[0] != 1 || asks[1] != 0 || p.d.typing.redials != 1 {
			t.Errorf("value reads by session %v, redials %d", asks, p.d.typing.redials)
		}
	})
}

// Nothing focused is "none".
func TestFocusedFieldNone(t *testing.T) {
	p := newHungFieldPhone(true)
	p.nothing = true
	p.d.typing = &typeCall{}
	if el, _, err := p.d.focusedField(t.Context()); el != nil || err != nil {
		t.Fatalf("focusedField %v, %v", el, err)
	}
	if got := p.d.typing.valueStat(); got != "none" {
		t.Errorf("value %q", got)
	}
}

// The value results are kept once each, in order.
func TestTypeCallValueStat(t *testing.T) {
	var c *typeCall
	c.noteValue("ok") // outside a call: nothing
	if c.valueStat() != "" {
		t.Error("nil typeCall")
	}
	c = &typeCall{}
	for _, r := range []string{"none", "ok", "none", "timeout", "ok"} {
		c.noteValue(r)
	}
	if got := c.valueStat(); got != "none+ok+timeout" {
		t.Errorf("valueStat %q", got)
	}
}

func TestTypeAcrossApps(t *testing.T) {
	const other = 301
	for _, tc := range []struct {
		name      string
		first     string // text in the other app on the first walk
		nextPID   int
		nextValue string
		want      string
	}{
		{"other app shows text", "lamp", other, "lamp", "unreadable"},
		{"other app looks identical", "", other, "", "unreadable"},
		{"lost after switch", "lamp", 0, "", "unreadable"},
		{"back with text", "lamp", hungApp.PID, "lamp", "shown"},
		{"back unchanged", "lamp", hungApp.PID, "", "unchanged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHungFieldPhone(true)
			p.afterPaste = func(walk int) (int, string) {
				if walk == 0 {
					return other, tc.first
				}
				return tc.nextPID, tc.nextValue
			}
			// Allow the normal keys fallback on a permanent switch. For
			// a return to the original app, inspect the paste verdict alone.
			back := tc.nextPID == hungApp.PID
			st, _, err := p.typeHere(t, "lamp", driver.TypeOptions{Append: back, Submit: true})
			if st.Checked != tc.want || (err == nil) != (tc.want == "shown") {
				t.Errorf("walks %d, checked %q, error %v", p.walks, st.Checked, err)
			}
			if (tc.want == "unreadable") != errors.Is(err, errOtherApp) {
				t.Errorf("another app: %v", err)
			}
			if (tc.want == "unchanged") != errors.Is(err, errNotTaken) {
				t.Errorf("not taken: %v", err)
			}
			if back {
				submitted := len(p.strokes) > 0 && p.strokes[len(p.strokes)-1].usage == keyEnter
				if p.walks < 2 || submitted != (tc.want == "shown") {
					t.Errorf("walks %d, keys %s", p.walks, strokesText(p.strokes))
				}
			} else if len(p.strokes) != 3 || p.strokes[2].usage != keyV || st.Fallback == "keys" {
				t.Errorf("expected only initial clear and paste, got %s", strokesText(p.strokes))
			}
		})
	}
}
