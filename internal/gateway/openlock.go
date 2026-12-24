package gateway

import (
	"context"
	"errors"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// A lock screen that asks for nothing (issue #309). Android's Swipe, which
// a phone has until the person sets a PIN, locks like any other, but
// protects nothing: whoever holds the phone swipes it away. A driver that
// can tell (driver.OpenLockReporter) lets Pinky open it without a saved PIN
// and without asking: when an agent's step finds the phone locked, where an
// unlock window would be used and with the same limits (mayUnlockLocked),
// and when the person clicks Unlock on the computer (Gateway.Unlock). Each
// time is a step of the task.
//
// Pinky enters nothing there. When the phone asks for a PIN after all, one
// set since it last told, the agent gets device_locked and the unlock card
// shows, as for any lock, and Pinky does not try again until the phone was
// unlocked. When opening fails for another reason, such as a timeout, the
// card shows too, but later steps try again. A run nobody started leaves this lock alone too: scheduled
// tasks skip a phone whose lock screen shows (docs/notes/schedules.md).

// The steps about opening such a lock screen.
const (
	openLockStep       = "Unlocked the phone, which asks for no PIN"
	openLockFailedStep = "Could not unlock the phone without a PIN, so nothing was entered"
)

// openedStaleMessage is windowStaleMessage for a lock that asked for
// nothing.
const openedStaleMessage = "The phone locked just before the action, and Pinky unlocked it, as it asks for no PIN. Nothing was done. Look at the screen and decide again."

// openLock opens the lease's phone when its lock screen asks for nothing
// and its agent may have it unlocked now. It returns windowOpened or
// windowNoNeed once the phone is unlocked, else windowUnused or
// windowFailed. approvalID and held are as for windowUnlock.
func (g *Gateway) openLock(l *lease, approvalID string, held bool) windowResult {
	d := l.dev
	may := func() bool { return !d.lockAsks && g.mayUnlockLocked(l, approvalID) }
	g.mu.Lock()
	dev, ok := d.dev.(driver.OpenLockReporter)
	ok = ok && may()
	g.mu.Unlock()
	if !ok {
		return windowUnused
	}
	// Asked afresh: the person may have set a PIN since the last look, and
	// a task's first step may come before any.
	ctx, cancel := context.WithTimeout(l.ctx, freshLockTimeout)
	_, open, err := dev.LockState(ctx)
	cancel()
	if err != nil {
		return windowUnused
	}
	g.setLockOpen(d, open)
	if !open {
		return windowUnused
	}
	r, err := g.unlockFor(l, held, "open the lock screen", func() (string, bool) { return "", may() },
		func(start time.Time, err error) { g.recordOpenLock(l, start, err) })
	g.lockAsked(d, err)
	if err != nil && l.ctx.Err() == nil {
		g.mu.Lock()
		d.openFailed = d.locked
		g.mu.Unlock()
		g.emit(Event{Kind: EventNeeds, DeviceID: d.id})
	}
	if r == windowUnlocked {
		return windowOpened
	}
	return r
}

// setLockOpen records whether the phone's lock screen asks for nothing.
func (g *Gateway) setLockOpen(d *device, open bool) {
	g.mu.Lock()
	changed := d.lockOpen != open
	d.lockOpen = open
	g.mu.Unlock()
	if changed {
		g.emit(Event{Kind: EventDevices, DeviceID: d.id})
		g.emit(Event{Kind: EventNeeds, DeviceID: d.id})
	}
}

// lockAsked records that the phone, whose lock screen should ask for
// nothing, asked for something (err): it counts as any lock from then on,
// until the phone is unlocked (setLockedLocked).
func (g *Gateway) lockAsked(d *device, err error) {
	if !errors.Is(err, driver.ErrPINNotEntered) {
		return
	}
	g.mu.Lock()
	d.lockAsks = true
	g.mu.Unlock()
	g.emit(Event{Kind: EventDevices, DeviceID: d.id})
	g.emit(Event{Kind: EventNeeds, DeviceID: d.id})
}

// opensLocked reports whether Pinky takes the phone's lock screen for one
// that asks for nothing.
func (d *device) opensLocked() bool { return d.lockOpen && !d.lockAsks }

// recordOpenLock adds opening the lock screen to the lease's task.
func (g *Gateway) recordOpenLock(l *lease, start time.Time, err error) {
	st := StepView{Text: openLockStep, Status: string(StatusSettled), At: start, Elapsed: time.Since(start)}
	switch {
	case errors.Is(err, driver.ErrPINNotEntered):
		st.Text, st.Status = openLockFailedStep, "pin_not_entered"
	case err != nil:
		st.Text, st.Status = openLockFailedStep, string(ErrInternal)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if l.ended {
		return
	}
	g.addStepLocked(l.task, st, "", "")
}

// noPINNeeded asks the phone whether its lock screen asks for nothing, for
// Unlock from the computer.
func (g *Gateway) noPINNeeded(d *device, dev driver.Device) bool {
	or, ok := dev.(driver.OpenLockReporter)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(g.ctx, freshLockTimeout)
	_, open, err := or.LockState(ctx)
	cancel()
	if err != nil {
		return false
	}
	g.setLockOpen(d, open)
	g.mu.Lock()
	defer g.mu.Unlock()
	return d.opensLocked()
}
