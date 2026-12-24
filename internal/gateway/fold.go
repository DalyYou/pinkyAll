package gateway

import (
	"context"
	"errors"
	"fmt"

	"github.com/DIYgod/pinky/internal/driver"
)

// A foldable phone's fold (driver.SwitchFold) is one more switch of
// phone_device, asked, recorded and put back like the others
// (docs/notes/device-switches.md). The driver sets it through
// driver.Folder rather than driver.Switcher, since a phone may fold
// without the other switches; and a driver.SwitchHaver has only some of
// those (an iPhone over CoreDevice turns its screen, and has the others
// through the helper). switcherOf puts them together, so the rest of the
// gateway sees one driver.Switcher; hasSwitch says which switches the
// phone has itself, and a change of one it has never moves the task to
// the helper.

// switcherOf returns dev's switches, its fold among them when it folds; nil
// when it has none.
func switcherOf(dev driver.Device) driver.Switcher {
	sw, _ := dev.(driver.Switcher)
	f, _ := dev.(driver.Folder)
	if f != nil && !f.Foldable() {
		f = nil
	}
	h, some := sw.(driver.SwitchHaver)
	if some && !hasAny(h) {
		sw = nil
	}
	if f == nil && (!some || sw == nil) {
		return sw
	}
	return folding{sw: sw, f: f}
}

// hasAny reports whether h has any of the switches in driver.Switches.
func hasAny(h driver.SwitchHaver) bool {
	for _, n := range driver.Switches {
		if h.HasSwitch(n) {
			return true
		}
	}
	return false
}

// hasSwitch reports whether dev has the switch itself, without the helper.
func hasSwitch(dev driver.Device, name string) bool {
	if name == driver.SwitchFold {
		f, ok := dev.(driver.Folder)
		return ok && f.Foldable()
	}
	sw, ok := dev.(driver.Switcher)
	if !ok {
		return false
	}
	if h, some := sw.(driver.SwitchHaver); some {
		return h.HasSwitch(name)
	}
	return true
}

// switchNames lists the switches of sw, in the order they are set.
func switchNames(sw driver.Switcher) []string {
	if s, ok := sw.(folding); ok && s.f != nil {
		return append(append([]string(nil), driver.Switches...), driver.SwitchFold)
	}
	return driver.Switches
}

// needsHelper reports whether want sets a switch other than the fold that
// dev lacks: one an iPhone or iPad over CoreDevice only has through the
// helper. A phone that lacks the fold does not fold through the helper
// either.
func needsHelper(dev driver.Device, want []switchSet) bool {
	for _, w := range want {
		if w.name != driver.SwitchFold && !hasSwitch(dev, w.name) {
			return true
		}
	}
	return false
}

// folding is a phone's switches with its fold, or a driver.SwitchHaver's.
type folding struct {
	sw driver.Switcher // nil: the phone has no other switch
	f  driver.Folder   // nil: the phone does not fold
}

func (s folding) Switch(ctx context.Context, name string) (string, error) {
	if name == driver.SwitchFold && s.f != nil {
		return s.f.Fold(ctx)
	}
	if !s.has(name) {
		return "", noOtherSwitch(name)
	}
	return s.sw.Switch(ctx, name)
}

func (s folding) SetSwitch(ctx context.Context, name, value string) error {
	if name == driver.SwitchFold && s.f != nil {
		return s.f.SetFold(ctx, value)
	}
	if !s.has(name) {
		return noOtherSwitch(name)
	}
	return s.sw.SetSwitch(ctx, name, value)
}

// has reports whether the phone has the switch other than the fold.
func (s folding) has(name string) bool {
	if s.sw == nil || name == driver.SwitchFold {
		return false
	}
	h, some := s.sw.(driver.SwitchHaver)
	return !some || h.HasSwitch(name)
}

// noOtherSwitch is what an iPhone over CoreDevice says of a switch it has
// only through the helper: a change of it moves the task to the helper
// (Session.Device), a read cannot.
func noOtherSwitch(name string) error {
	return fmt.Errorf("an iPhone or iPad on CoreDevice has %s through Pinky on the iPhone, which a change moves the task to when it is installed: %w", switchNoun(name), driver.ErrUnsupported)
}

// noteMaybeChanged adds a change that failed to the task's change log when
// the phone may have changed all the same: a fold whose hinge reports went
// out before the driver could tell, or any switch whose answer was lost
// (the read back failed, or the wait ran out). The value read now is what
// is put back from. When the read fails too, the phone may have the value
// asked for or still the one before: the log keeps both. Putting back
// compares as always, so a change the person made meanwhile stays.
func (g *Gateway) noteMaybeChanged(ctx context.Context, l *lease, sw driver.Switcher, w switchSet, err error) {
	if errors.Is(err, driver.ErrUnsupported) {
		return
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), setSwitchTimeout)
	defer cancel()
	now, err := sw.Switch(rctx, w.name)
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case err != nil:
		g.noteUnsureLocked(l, w)
	case !sameValue(w.name, now, w.was):
		g.noteSwitchLocked(l, w.name, w.was, now)
	}
}
