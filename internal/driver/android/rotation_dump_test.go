package android

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// uiautomator puts the rotation back to what it was when its dump began.
// A rotation set meanwhile waits for the dump, so that it stays.
func TestSetRotationDuringDump(t *testing.T) {
	f := startFakeADB(t)
	f.props = map[string]string{"pixel": pixelProps}
	var mu sync.Mutex
	rotation := "free"
	reading := make(chan struct{})
	f.run = func(_, service string) (string, bool) {
		if strings.HasPrefix(service, "exec:uiautomator dump") {
			mu.Lock()
			was := rotation
			mu.Unlock()
			close(reading)
			time.Sleep(200 * time.Millisecond)
			mu.Lock()
			rotation = was
			mu.Unlock()
			return `<hierarchy rotation="0"><node package="com.android.settings" bounds="[0,0][1080,2400]" /></hierarchy>`, true
		}
		mu.Lock()
		defer mu.Unlock()
		out := ""
		switch cmd := strings.TrimPrefix(service, "shell,v2,raw:cmd window user-rotation"); cmd {
		case "":
			out = rotation + "\n"
		default:
			rotation = strings.TrimSpace(cmd)
		}
		b := binary.LittleEndian.AppendUint32([]byte{1}, uint32(len(out)))
		b = append(b, out...)
		return string(append(b, 3, 1, 0, 0, 0, 0)), true
	}
	d := &Device{client: f.config().Client}
	d.info.ID = "pixel"
	ctx := context.Background()
	read := make(chan error, 1)
	go func() {
		_, err := d.dumpUI(ctx)
		read <- err
	}()
	<-reading
	if err := d.SetSwitch(ctx, driver.SwitchRotation, driver.RotationLandscape); err != nil {
		t.Fatal(err)
	}
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if got, err := d.Switch(ctx, driver.SwitchRotation); err != nil || got != driver.RotationLandscape {
		t.Fatalf("rotation %q after the screen was read, want landscape (%v)", got, err)
	}
}

// A read that is cancelled, as when the person stops the task, returns at
// once, but uiautomator may still run on the phone and put the rotation back
// when it ends: a rotation set after it waits for that too.
func TestSetRotationAfterCancelledDump(t *testing.T) {
	f := startFakeADB(t)
	f.props = map[string]string{"pixel": pixelProps}
	var mu sync.Mutex
	rotation := "free"
	reading, end := make(chan struct{}), make(chan struct{})
	f.run = func(_, service string) (string, bool) {
		if strings.HasPrefix(service, "exec:uiautomator dump") {
			mu.Lock()
			was := rotation
			mu.Unlock()
			close(reading)
			<-end
			mu.Lock()
			rotation = was
			mu.Unlock()
			return `<hierarchy rotation="0"><node package="com.android.settings" bounds="[0,0][1080,2400]" /></hierarchy>`, true
		}
		mu.Lock()
		defer mu.Unlock()
		out := ""
		switch cmd := strings.TrimPrefix(service, "shell,v2,raw:cmd window user-rotation"); cmd {
		case "":
			out = rotation + "\n"
		default:
			rotation = strings.TrimSpace(cmd)
		}
		return shellReply(out), true
	}
	d := &Device{client: f.config().Client}
	d.info.ID = "pixel"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	read := make(chan error, 1)
	go func() {
		_, err := d.dumpUI(ctx)
		read <- err
	}()
	<-reading
	cancel()
	select {
	case err := <-read:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the cancelled read: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the cancelled read waits for the phone")
	}
	set := make(chan error, 1)
	go func() { set <- d.SetSwitch(context.Background(), driver.SwitchRotation, driver.RotationLandscape) }()
	select {
	case err := <-set:
		t.Errorf("the rotation was set while uiautomator ran (%v)", err)
		set <- err
	case <-time.After(200 * time.Millisecond):
	}
	close(end)
	if err := <-set; err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got, err := d.Switch(context.Background(), driver.SwitchRotation); err != nil || got != driver.RotationLandscape {
		t.Fatalf("rotation %q after the cancelled read, want landscape (%v)", got, err)
	}
}

// Android takes a rotation up from its settings a moment after the command:
// first locked at the angle of last time, then at the new one. Neither that
// nor the old rotation read back means that the screen did not turn.
func TestSetRotationTakesHoldLater(t *testing.T) {
	f := startFakeADB(t)
	f.props = map[string]string{"pixel": pixelProps}
	var mu sync.Mutex
	rotation, next := "free", ""
	var set time.Time
	f.run = func(_, service string) (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		out := ""
		switch cmd := strings.TrimPrefix(service, "shell,v2,raw:cmd window user-rotation"); {
		case cmd == "":
			switch since := time.Since(set); {
			case next == "":
			case since > 200*time.Millisecond:
				rotation, next = next, ""
			case since > 100*time.Millisecond:
				rotation = "lock 1"
			}
			out = rotation + "\n"
		case cmd != service:
			next, set = strings.TrimSpace(cmd), time.Now()
		}
		b := binary.LittleEndian.AppendUint32([]byte{1}, uint32(len(out)))
		b = append(b, out...)
		return string(append(b, 3, 1, 0, 0, 0, 0)), true
	}
	d := &Device{client: f.config().Client}
	d.info.ID = "pixel"
	for _, want := range []string{driver.RotationReverseLandscape, driver.RotationAuto} {
		if err := d.SetSwitch(context.Background(), driver.SwitchRotation, want); err != nil {
			t.Fatal(err)
		}
		if got, err := d.Switch(context.Background(), driver.SwitchRotation); err != nil || got != want {
			t.Fatalf("rotation %q, want %s (%v)", got, want, err)
		}
	}
}

// Now and then a rotation set by the command is lost: the settings still hold
// the old one seconds later. Writing the settings then does it, and is given
// its moment too.
func TestSetRotationLost(t *testing.T) {
	f := startFakeADB(t)
	f.props = map[string]string{"pixel": pixelProps}
	var mu sync.Mutex
	var set time.Time
	f.run = func(_, service string) (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		out := ""
		switch strings.TrimPrefix(service, "shell,v2,raw:") {
		case "cmd window user-rotation":
			out = "free\n"
			if !set.IsZero() && time.Since(set) > 100*time.Millisecond {
				out = "lock 3\n"
			}
		case "settings put system accelerometer_rotation 0; settings put system user_rotation 3":
			set = time.Now()
		}
		b := binary.LittleEndian.AppendUint32([]byte{1}, uint32(len(out)))
		b = append(b, out...)
		return string(append(b, 3, 1, 0, 0, 0, 0)), true
	}
	d := &Device{client: f.config().Client}
	d.info.ID = "pixel"
	if err := d.SetSwitch(context.Background(), driver.SwitchRotation, driver.RotationReverseLandscape); err != nil {
		t.Fatal(err)
	}
}
