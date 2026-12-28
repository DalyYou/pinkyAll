package ios

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// typeCall is what one Type call keeps about remoteAXService (Device.typing).
//
// Some apps' fields never answer a read of their value (axpAttrValue alone)
// while the same session reads the element whole, value among its
// attributes, and walks the app (GitHub issue #310, SkinX's doctor search
// field over Wi-Fi). The read gives up after raxRequestTimeout and leaves
// the session broken, so everything after it in the call went without
// remoteAXService: the paste was not watched, the check could only say the
// field could not be read, and the keys fallback found no keyboard to probe.
// So once a value read got no answer, the call does not ask the value again
// (fieldValue: the field cannot be read), and where it needs
// remoteAXService it connects again (typeRAX).
type typeCall struct {
	values  []string // how reads of the focused field's value went, each once, in order: "ok", "none", "error", "timeout"
	hung    bool     // a value read got no answer
	redials int      // connections made again (typeRAX)
	lost    bool     // lookUnfocused's walk broke the session
	// none: the app reported no field with focus as the call began
	// (lookUnfocused). focused: a later read found one.
	none, focused bool
	// What the app showed then: its text, nil when that could not be read
	// whole, and whether an on-screen keyboard showed. False says little:
	// not every keyboard is recognized.
	unfocused *shownText
	keyboard  bool
}

// maxTypeRedials bounds typeRAX's connections in one Type call: one is
// enough for a session that only a value read broke; a fresh session that
// breaks again has something else wrong, and each dial costs up to
// raxDialWait.
const maxTypeRedials = 2

// errValueHung is fieldValue's error once a read of the field's value got
// no answer in this Type call.
var errValueHung = errors.New("remote accessibility: the field's value did not answer before, so it is not asked again")

// noteValue records how a value read went.
func (c *typeCall) noteValue(result string) {
	if c != nil && !slices.Contains(c.values, result) {
		c.values = append(c.values, result)
	}
}

// valueStat is TypeStats.Value.
func (c *typeCall) valueStat() string {
	if c == nil {
		return ""
	}
	return strings.Join(c.values, "+")
}

// fieldValue reads el's value, unless a value read got no answer before in
// this Type call. Callers hold inputMu.
func (d *Device) fieldValue(ctx context.Context, rax *raxSession, el *axpObject) (string, error) {
	tc := d.typing
	if tc != nil && tc.hung {
		return "", errValueHung
	}
	v, err := rax.stringAttribute(ctx, el, axpAttrValue)
	switch {
	case err == nil:
		tc.noteValue("ok")
	case errors.Is(err, errRAXTimeout):
		tc.noteValue("timeout")
		if tc != nil {
			tc.hung = true
		}
	default:
		tc.noteValue("error")
	}
	return v, err
}

// typeRAX is raxNow for a Type call's steps; after a value read broke the
// session (fieldValue), or lookUnfocused's walk did, it connects again, waiting up to raxDialWait, at
// most maxTypeRedials times in the call. Callers hold inputMu.
func (d *Device) typeRAX(ctx context.Context) (*raxSession, error) {
	rax, err := d.raxNow()
	tc := d.typing
	if err == nil || tc == nil || !tc.hung && !tc.lost || tc.redials >= maxTypeRedials || ctx.Err() != nil {
		return rax, err
	}
	tc.redials++
	c, cancel := context.WithTimeout(ctx, raxDialWait)
	defer cancel()
	return d.raxReady(c)
}
