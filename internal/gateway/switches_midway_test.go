package gateway

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/policy"
)

// midwayDev is a phone that changes a setting before its answer arrives:
// hold makes the next change wait there, until the returned answer lets it
// come, or lets it fail with an error.
type midwayDev struct {
	*extraDev
	changed chan struct{}
	reply   chan error

	// drop loses the connection at the next change, "before" it reaches
	// the phone or "after"; gone is a connection lost.
	drop string
	gone bool
}

var errGone = errors.New("the connection dropped")

func (x *midwayDev) Switch(ctx context.Context, name string) (string, error) {
	if x.gone {
		return "", errGone
	}
	return x.extraDev.Switch(ctx, name)
}

func (x *midwayDev) hold() (changed <-chan struct{}, answer func(error)) {
	x.changed, x.reply = make(chan struct{}), make(chan error, 1)
	return x.changed, func(err error) { x.reply <- err }
}

// answer waits as a driver does: a cancelled call gets no answer.
func (x *midwayDev) answer(ctx context.Context) error {
	if x.changed == nil {
		return nil
	}
	close(x.changed)
	x.changed = nil
	select {
	case err := <-x.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (x *midwayDev) SetSwitch(ctx context.Context, name, value string) error {
	if drop := x.drop; drop != "" {
		x.drop, x.gone = "", true
		if drop == "before" {
			return errGone
		}
	}
	if err := x.extraDev.SetSwitch(ctx, name, value); err != nil {
		return err
	}
	if x.gone {
		return errGone
	}
	return x.answer(ctx)
}

func (x *midwayDev) LaunchLocale(ctx context.Context, app string, loc driver.Locale) (func(context.Context) error, error) {
	undo, err := x.extraDev.LaunchLocale(ctx, app, loc)
	if err != nil {
		return nil, err
	}
	return undo, x.answer(ctx)
}

// A task that ends while a change is on its way to the phone puts that one
// back too, along with what it changed before.
func TestPhoneDeviceStoppedMidway(t *testing.T) {
	for _, first := range []string{"", "landscape"} {
		t.Run("after "+first, func(t *testing.T) {
			ctx := context.Background()
			x, g := newMidwayGateway(t)
			s, _ := connect(t, g, "Test landscape")
			if first != "" {
				mustStatus(t, s.Device(ctx, DeviceRequest{Rotation: first}), StatusSettled)
			}
			changed, answer := x.hold()
			done := make(chan *Result, 1)
			go func() { done <- s.Device(ctx, DeviceRequest{Rotation: "upside_down"}) }()
			<-changed
			if err := g.Stop("pixel"); err != nil {
				t.Fatal(err)
			}
			answer(nil)
			<-done
			g.Flush()
			steps := deviceSteps(g, s)
			if v := x.SwitchValue(driver.SwitchRotation); v != "portrait" || steps[len(steps)-1] != "Put the screen's rotation back to portrait" {
				t.Errorf("rotation %q after the task, steps %q", v, steps)
			}
		})
	}
}

// Quitting Pinky ends the task the same way.
func TestPhoneDeviceQuitMidway(t *testing.T) {
	x, g := newMidwayGateway(t)
	s, _ := connect(t, g, "Test dark mode")
	changed, answer := x.hold()
	go s.Device(context.Background(), DeviceRequest{Appearance: "dark"})
	<-changed
	time.AfterFunc(50*time.Millisecond, func() { answer(nil) })
	g.Close()
	if v := x.SwitchValue(driver.SwitchAppearance); v != "light" {
		t.Errorf("appearance %q after Pinky quit, want light", v)
	}
}

// So does an app that was opening in another language.
func TestLaunchInLanguageStoppedMidway(t *testing.T) {
	ctx := context.Background()
	x, g := newMidwayGateway(t)
	s, _ := connect(t, g, "Check the Japanese strings")
	changed, _ := x.hold()
	done := make(chan *Result, 1)
	go func() { done <- s.Act(ctx, Call{}, Action{Tool: "launch", App: "Settings", Language: "ja"}) }()
	<-changed
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	<-done
	g.Flush()
	if got := x.AppLocale("com.android.settings"); got != "" {
		t.Errorf("Settings' language %q after the task, steps %q", got, deviceSteps(g, s))
	}
}

// A change whose call the agent cancelled, or whose answer was lost, may
// have happened: the end of the task puts it back.
func TestPhoneDeviceNoAnswer(t *testing.T) {
	for _, cancelled := range []bool{true, false} {
		t.Run(fmt.Sprintf("cancelled %v", cancelled), func(t *testing.T) {
			x, g := newMidwayGateway(t)
			s, _ := connect(t, g, "Test dark mode")
			changed, answer := x.hold()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan *Result, 1)
			go func() { done <- s.Device(ctx, DeviceRequest{Appearance: "dark"}) }()
			<-changed
			if cancelled {
				cancel()
				answer(nil)
			} else {
				answer(errors.New("the connection dropped"))
			}
			<-done
			release(t, g, s)
			if v := x.SwitchValue(driver.SwitchAppearance); v != "light" {
				t.Errorf("appearance %q after the task, want light; steps %q", v, deviceSteps(g, s))
			}
		})
	}
}

// When the connection drops during a change and nothing can be read back,
// the phone may have the new value or the one before: either is put back,
// and any other is the person's.
func TestPhoneDeviceConnectionLost(t *testing.T) {
	const back = "Put the screen's rotation back to portrait"
	for _, c := range []struct{ name, first, next, drop, person, want, step string }{
		{"never arrived", "landscape", "upside_down", "before", "", "portrait", back},
		{"arrived", "landscape", "upside_down", "after", "", "portrait", back},
		{"first value never arrived", "landscape", "portrait", "before", "", "portrait", back},
		{"first value arrived", "landscape", "portrait", "after", "", "portrait", back},
		{"only change never arrived", "", "landscape", "before", "", "portrait", back},
		{"only change arrived", "", "landscape", "after", "", "portrait", back},
		{"the person's", "landscape", "upside_down", "before", "reverse_landscape", "reverse_landscape", "Left the screen's rotation as the person set it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			x, g := newMidwayGateway(t)
			s, _ := connect(t, g, "Test landscape")
			if c.first != "" {
				mustStatus(t, s.Device(ctx, DeviceRequest{Rotation: c.first}), StatusSettled)
			}
			x.drop = c.drop
			if res := s.Device(ctx, DeviceRequest{Rotation: c.next}); res.Error == "" {
				t.Fatalf("result %+v", res)
			}
			x.gone = false
			if c.person != "" {
				if err := x.extraDev.SetSwitch(ctx, driver.SwitchRotation, c.person); err != nil {
					t.Fatal(err)
				}
			}
			release(t, g, s)
			steps := deviceSteps(g, s)
			if v := x.SwitchValue(driver.SwitchRotation); v != c.want || steps[len(steps)-1] != c.step {
				t.Errorf("rotation %q after the task, want %q; steps %q", v, c.want, steps)
			}
		})
	}
}

// A later change that the phone confirms settles what a lost one left
// open: the lost one's value is then the person's.
func TestPhoneDeviceConfirmedAfterLost(t *testing.T) {
	ctx := context.Background()
	x, g := newMidwayGateway(t)
	s, _ := connect(t, g, "Test landscape")
	x.drop = "before"
	if res := s.Device(ctx, DeviceRequest{Rotation: "upside_down"}); res.Error == "" {
		t.Fatalf("result %+v", res)
	}
	x.gone = false
	mustStatus(t, s.Device(ctx, DeviceRequest{Rotation: "landscape"}), StatusSettled)
	if err := x.extraDev.SetSwitch(ctx, driver.SwitchRotation, "upside_down"); err != nil {
		t.Fatal(err)
	}
	release(t, g, s)
	if v := x.SwitchValue(driver.SwitchRotation); v != "upside_down" {
		t.Errorf("rotation %q after the task, want the person's upside_down", v)
	}
}

// A change the agent cancelled before it went out is not the task's: what
// the person set there meanwhile stays.
func TestPhoneDeviceCancelledBefore(t *testing.T) {
	x, g := newMidwayGateway(t)
	s, _ := connect(t, g, "Test dark mode in landscape")
	changed, answer := x.hold()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan *Result, 1)
	go func() { done <- s.Device(ctx, DeviceRequest{Rotation: "landscape", Appearance: "dark"}) }()
	<-changed // the rotation; the appearance comes next
	if err := x.extraDev.SetSwitch(context.Background(), driver.SwitchAppearance, "dark"); err != nil {
		t.Fatal(err)
	}
	cancel()
	answer(nil)
	<-done
	release(t, g, s)
	if v := x.SwitchValue(driver.SwitchRotation); v != "portrait" {
		t.Errorf("rotation %q after the task, want portrait", v)
	}
	if v := x.SwitchValue(driver.SwitchAppearance); v != "dark" {
		t.Errorf("appearance %q after the task, want the person's dark; steps %q", v, deviceSteps(g, s))
	}
}

type midwayProvider struct {
	*demo.Provider
	x *midwayDev
}

func (p midwayProvider) Open(context.Context, string) (driver.Device, error) { return p.x, nil }

func newMidwayGateway(t *testing.T) (*midwayDev, *Gateway) {
	t.Helper()
	x := &midwayDev{extraDev: newExtraDev("pixel", "Pixel 9")}
	x.SetVirtual(true) // no Phone settings approval
	g := newExtraGateway(t, x.extraDev, func(o *Options) {
		o.Providers = []driver.Provider{midwayProvider{demo.NewProvider(driver.Android, x.Device), x}}
	})
	if err := g.Policy().SetPreset(policy.PresetPayments); err != nil {
		t.Fatal(err)
	}
	return x, g
}
