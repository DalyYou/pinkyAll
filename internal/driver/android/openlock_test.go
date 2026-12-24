package android

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// swipePhone is a phone on its lock screen Swipe. `wm dismiss-keyguard`
// opens it, but Android takes most of a second for it: the lock shows until
// the phone has been asked about it looks times.
type swipePhone struct {
	mu        sync.Mutex
	looks     int
	dismissed bool
	dumps     int
}

func (p *swipePhone) device(t *testing.T) *Device {
	f := startFakeADB(t)
	f.props = map[string]string{"pixel": pixelProps}
	f.run = func(_, service string) (string, bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		switch cmd := strings.TrimPrefix(service, "shell:"); {
		case strings.HasPrefix(service, "exec:uiautomator dump"):
			// The read takes longer than the lock screen needs to go.
			p.dumps++
			p.looks = 0
			return `<hierarchy rotation="0"><node package="com.android.systemui" text="16:30" enabled="true" bounds="[0,0][1080,2400]" /></hierarchy>`, true
		case cmd == "wm dismiss-keyguard":
			p.dismissed = true
			return "", true
		case cmd == keyguardCmd:
			if !p.dismissed || p.looks > 0 {
				if p.dismissed {
					p.looks--
				}
				return "      showing=true\n      secure=false\n", true
			}
			return "      showing=false\n      secure=false\n", true
		}
		return "", true
	}
	d := &Device{client: f.config().Client, cfg: Config{Logf: t.Logf}}
	d.info.ID = "pixel"
	// No companion: the screen is read with uiautomator.
	d.comp.retryAt = time.Now().Add(time.Hour)
	return d
}

// A lock that asks for nothing goes away by itself once dismissed: Pinky
// waits for that and does not read the screen, which takes seconds.
func TestDismissOpenLock(t *testing.T) {
	p := &swipePhone{looks: 3}
	d := p.device(t)
	ctx := context.Background()
	if locked, open, err := d.LockState(ctx); err != nil || !locked || !open {
		t.Fatalf("locked %v, open %v, %v", locked, open, err)
	}
	gone, err := d.dismissOpenLock(ctx)
	if err != nil || !gone {
		t.Fatalf("gone %v, %v", gone, err)
	}
	if p.dumps != 0 {
		t.Errorf("read the screen %d times", p.dumps)
	}
}

// A lock screen that goes away while Pinky reads the screen for a PIN pad
// is gone: a swipe up for the pad would land in the app in front.
func TestWaitBouncerSeesTheLockGo(t *testing.T) {
	p := &swipePhone{looks: 100, dismissed: true}
	d := p.device(t)
	b, err := d.waitBouncer(context.Background(), 0)
	if err != nil || b.kind != bouncerGone {
		t.Fatalf("bouncer %v, %v; want gone", b.kind, err)
	}
	if p.dumps != 1 {
		t.Errorf("read the screen %d times", p.dumps)
	}
}
