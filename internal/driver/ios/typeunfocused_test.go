package ios

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// chatWalk is an app that reports no focus: a box, an on-screen keyboard
// when keyboard is set, and more.
func chatWalk(keyboard bool, more ...string) []raxElement {
	app := &axpObject{PID: 300, ID: 1, IsApp: true}
	els := []raxElement{{Object: app, Parent: -1}}
	add := func(e raxElement) {
		e.Object = &axpObject{PID: 300, ID: uint64(len(els) + 1)}
		e.IsElement, e.Visible = true, true
		els = append(els, e)
	}
	add(raxElement{Label: "Say something"})
	if keyboard {
		add(raxElement{Type: xcKeyboard, Label: "Keyboard"})
	}
	for _, l := range more {
		add(raxElement{Label: l})
	}
	return els
}

// unfocusedPhone answers walks with els, and that nothing has focus. While
// hang is set, reads of elements get no answer, which breaks the session;
// dialing gives a new one unless noDial is.
type unfocusedPhone struct {
	d            *Device
	els          []raxElement
	hang, noDial bool
}

func newUnfocusedPhone(els []raxElement) *unfocusedPhone {
	p := &unfocusedPhone{d: newHungFieldPhone(false).d, els: els}
	p.d.rax, p.d.typing = p.session(), &typeCall{}
	p.d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
		if p.noDial {
			return nil, errRAXTimeout
		}
		return p.session(), nil
	}
	return p
}

func (p *unfocusedPhone) session() *raxSession {
	s := idleRAX()
	s.answer = func(r axpRequest) (*axpResponse, error) {
		ok := func(v any) (*axpResponse, error) { return &axpResponse{RequestType: r.Type, Result: v}, nil }
		switch r.Type {
		case axpReqFrontmostApp:
			return ok(p.els[0].Object)
		case axpReqAttribute:
			return ok(nil)
		}
		if p.hang {
			return nil, errRAXTimeout
		}
		e := p.els[r.Object.ID-1]
		ad := axpDict{axpAttrLabel: e.Label, axpAttrIsElement: e.IsElement, axpAttrIsVisible: true, axpAttrAutomationType: uint64(e.Type)}
		if e.Object.IsApp {
			var kids []any
			for _, k := range p.els[1:] {
				kids = append(kids, k.Object)
			}
			ad[axpAttrChildren] = kids
		}
		return ok(ad)
	}
	return s
}

// check is typing's end with submit: its error, TypeStats.Checked and
// whether Return or keys went out.
func (p *unfocusedPhone) check(t *testing.T) (error, string, bool) {
	t.Helper()
	st, sent := TypeStats{Method: "paste"}, false
	_, err := finishType(t.Context(), "lamp", driver.TypeOptions{Submit: true}, nil, &st, typeSteps{
		check: func(method string, pbErr error) (string, error) {
			return p.d.checkTyped(t.Context(), "lamp", false, nil, false, nil, method, pbErr, &st)
		},
		look:     func() {},
		canProbe: func() bool { return true },
		keys:     func([]keyStroke) error { sent = true; return nil },
		submit:   func() error { sent = true; return nil },
	})
	return err, st.Checked, sent
}

// otherApp is els as another process's.
func otherApp(els []raxElement) []raxElement {
	for i := range els {
		o := *els[i].Object
		o.PID = 301
		els[i].Object = &o
	}
	return els
}

// Nothing had focus before typing nor after (GitHub issue #449): always an
// error, which says what the app showed, without Return or keys.
func TestUnfocusedError(t *testing.T) {
	for _, c := range []struct {
		name          string
		before, after []raxElement
		want          error
	}{
		{"nothing seen", chatWalk(false), chatWalk(false), errUnfocused},
		{"the text shows", chatWalk(false), chatWalk(false, "lamp"), errUnfocusedShown},
		{"the text shows, keyboard before", chatWalk(true), chatWalk(false, "lamp"), errUnfocusedBoth},
		{"the text showed before", chatWalk(false, "lamp"), chatWalk(false, "lamp"), errUnfocused},
		{"keyboard before", chatWalk(true), chatWalk(false), errUnfocusedKeyboard},
		{"another process before", otherApp(chatWalk(false)), chatWalk(false, "lamp"), errUnfocused},
	} {
		p := newUnfocusedPhone(c.before)
		p.d.lookUnfocused(t.Context())
		p.els = c.after
		err, checked, sent := p.check(t)
		if !errors.Is(err, c.want) || c.want == errUnfocusedShown && errors.Is(err, errUnfocusedBoth) || checked != "unfocused" || sent {
			t.Errorf("%s: %v (%s), sent %v, want %v", c.name, err, checked, sent, c.want)
		}
	}
}

// A first walk that was cut short says nothing of what is new.
func TestUnfocusedCutWalk(t *testing.T) {
	p := newUnfocusedPhone(chatWalk(false, make([]string, raxLimits.MaxElements+1)...))
	p.d.lookUnfocused(t.Context())
	if !p.d.typing.none || p.d.typing.unfocused != nil {
		t.Errorf("kept %+v of a walk cut short", p.d.typing.unfocused)
	}
}

// The walk breaks the session: Pinky connects again, and when it cannot,
// so that the focus is not read after typing, the result is an error all
// the same, and Return is not pressed.
func TestUnfocusedWalkFails(t *testing.T) {
	for _, noDial := range []bool{false, true} {
		p := newUnfocusedPhone(chatWalk(true))
		p.hang, p.noDial = true, noDial
		p.d.lookUnfocused(t.Context())
		p.hang = false
		if _, err := p.d.raxNow(); (err != nil) != noDial {
			t.Errorf("no dial %v: session %v", noDial, err)
		}
		want := "unfocused"
		if noDial {
			want = "unreadable"
		}
		if err, checked, sent := p.check(t); !errors.Is(err, errUnfocused) || checked != want || sent {
			t.Errorf("no dial %v: %v (%s), sent %v", noDial, err, checked, sent)
		}
	}
}

// Type looks at the app before it saves the pasteboard, only for text.
func TestTypeLooksWhenUnfocused(t *testing.T) {
	for text, want := range map[string]string{"lamp": "none, keyboard showing", "": "none"} {
		p := newUnfocusedPhone(chatWalk(true))
		p.d.closed = true // no keyboard to attach here
		if err := p.d.Type(t.Context(), text, driver.TypeOptions{}); err == nil {
			t.Fatal("a keyboard was attached")
		}
		if st := p.d.LastTypeStats(); st.Before != want {
			t.Errorf("%q: before %q, want %q", text, st.Before, want)
		}
	}
}
