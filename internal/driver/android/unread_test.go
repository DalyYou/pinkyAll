package android

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/DIYgod/pinky/internal/driver"
)

// TestUnreadWiFiConnection: a connection over the network whose phone does
// not answer when List asks what it is, as a Galaxy A12 whose Wi-Fi sleeps
// while it charges on its cable, is no phone of its own. It was listed
// online under its adb serial, an address or a name, next to the phone on
// its cable; the gateway opened it under that serial and kept it, one more
// phone for each port Wireless debugging took.
func TestUnreadWiFiConnection(t *testing.T) {
	const (
		serial = "R58M30ABCDE"
		guid   = "adb-" + serial + "-kIY2HE"
		named  = guid + connectSuffix
		addr   = "192.168.1.5:37317"
		props  = "SM-A127F\n13\n33\nGalaxy A12\n" + serial + "\npinky-boot=" + serial + "\npinky-booted=1\n"
		cable  = serial + "\tdevice usb:1-1 product:a12s model:SM_A127F device:a12s transport_id:1"
	)
	wifi := func(serial, state string) string {
		return serial + "\t" + state + " product:a12s model:SM_A127F device:a12s transport_id:2"
	}
	type phone struct {
		id, conn string
		state    driver.State
		detail   string
	}
	onCable := phone{serial, "usb", driver.StateOnline, ""}
	for _, tc := range []struct {
		name    string
		devices []string
		kept    bool // addr is where the paired phone was last connected
		want    []phone
	}{
		{"a cable and the phone's kept address", []string{cable, wifi(addr, "device")}, true, []phone{onCable}},
		{"a cable and the discovery's connection", []string{cable, wifi(named, "device")}, false, []phone{onCable}},
		{"a cable and an address nobody knows", []string{cable, wifi(addr, "device")}, false, []phone{onCable}},
		{"a cable and a connection adb lists as offline", []string{wifi(named, "offline"), cable}, false, []phone{onCable}},
		{"the phone's kept address alone", []string{wifi(addr, "device")}, true,
			[]phone{{serial, "wifi", driver.StateOffline, unreadDetail}}},
		{"the discovery's connection alone", []string{wifi(named, "device")}, false,
			[]phone{{serial, "wifi", driver.StateOffline, unreadDetail}}},
		{"an address nobody knows alone", []string{wifi(addr, "device")}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, p := newFakeADB(t)
			if tc.kept {
				if err := p.net.setPairedAddr(guid, addr); err != nil {
					t.Fatal(err)
				}
			}
			// Only the cable's connection answers.
			f.set(func(f *fakeADB) {
				f.devices = tc.devices
				f.props = map[string]string{serial: props}
			})
			infos, err := p.List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(infos) != len(tc.want) {
				t.Fatalf("listed %+v, want %+v", infos, tc.want)
			}
			for i, w := range tc.want {
				if in := infos[i]; in.ID != w.id || in.Connection != w.conn || in.State != w.state || (w.detail != "" && in.Detail != w.detail) {
					t.Errorf("listed %+v, want %+v", in, w)
				}
			}
			// Once the phone answers there, the connection is the phone's.
			f.set(func(f *fakeADB) {
				f.props[addr], f.props[named] = props, props
			})
			infos, err = p.List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(infos) != 1 || infos[0].ID != serial || infos[0].State != driver.StateOnline || infos[0].Name != "Galaxy A12" {
				t.Errorf("once it answers: listed %+v, want the Galaxy A12 online as %s", infos, serial)
			}
		})
	}
}

// TestUnreadWiFiConnectionNotOnline: a connection at an address that adb
// does not list as online, and that the driver cannot place, stays listed
// by its address with what adb says of it: the person may have to allow
// this computer on the phone.
func TestUnreadWiFiConnectionNotOnline(t *testing.T) {
	f, p := newFakeADB(t)
	f.set(func(f *fakeADB) {
		f.devices = []string{"192.168.1.5:5555\tunauthorized transport_id:3"}
	})
	infos, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].ID != "192.168.1.5:5555" || infos[0].State != driver.StateUnauthorized {
		t.Errorf("listed %+v, want the address, unauthorized", infos)
	}
}

// TestUnreadConnectionReadBefore: a phone connected with "adb connect" that
// leaves its Wi-Fi stays the phone it was. adb goes on listing its
// connection as offline while it tries it again, and the phone was listed a
// second time, by its address, next to itself.
func TestUnreadConnectionReadBefore(t *testing.T) {
	const (
		serial = "R58M30ABCDE"
		addr   = "192.168.1.5:5555"
		about  = " product:a12s model:SM_A127F device:a12s transport_id:"
		props  = "SM-A127F\n13\n33\nMia's phone\n" + serial + "\npinky-boot=" + serial + "\npinky-booted=1\n"
	)
	f, p := newFakeADB(t)
	for _, tc := range []struct {
		when, device, answers string
		id                    string
		state                 driver.State
		detail                string
	}{
		{"read", "\tdevice" + about + "2", props, serial, driver.StateOnline, ""},
		{"offline", "\toffline" + about + "2", "", serial, driver.StateOffline, ""},
		{"back, and not answering yet", "\tdevice" + about + "2", "", serial, driver.StateOffline, unreadDetail},
		{"another connection to the address, maybe another phone's", "\tunauthorized" + about + "3", "", addr, driver.StateUnauthorized,
			"Unlock the phone and allow USB debugging for this computer."},
	} {
		p.dropProps(addr) // as identity.gone does each time adb's state of it changes
		f.set(func(f *fakeADB) {
			f.devices = []string{addr + tc.device}
			f.props = map[string]string{}
			if tc.answers != "" {
				f.props[addr] = tc.answers
			}
		})
		infos, err := p.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(infos) != 1 || infos[0].ID != tc.id || infos[0].State != tc.state || infos[0].Detail != tc.detail {
			t.Errorf("%s: listed %+v, want %s, %s, %q", tc.when, infos, tc.id, tc.state, tc.detail)
		}
	}
}

// TestUnreadLogged: a connection over the network that List leaves out,
// because its phone did not answer when asked which it is and the driver
// does not know whose it is, is in the log at Info, once, and again only
// after its phone answered or the connection went away. Such a phone never
// shows up in Pinky, and with its error at Debug only, Send Feedback's
// diagnostics said nothing about it (GitHub DIYgod/pinky#296).
func TestUnreadLogged(t *testing.T) {
	const (
		addr  = "192.168.1.5:5555"
		props = "SM-A127F\n13\n33\nGalaxy A12\nR58M30ABCDE\npinky-boot=R58M30ABCDE\npinky-booted=1\n"
	)
	f := startFakeADB(t)
	var (
		mu   sync.Mutex
		said []string
	)
	cfg := f.config()
	cfg.Infof = func(format string, args ...any) {
		if line := fmt.Sprintf(format, args...); strings.Contains(line, "left out") {
			mu.Lock()
			said = append(said, line)
			mu.Unlock()
		}
	}
	p := NewProvider(cfg)
	list := func(when string, want int) {
		t.Helper()
		mu.Lock()
		said = nil
		mu.Unlock()
		infos, err := p.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(said) != want {
			t.Errorf("%s: logged %q, want %d line(s)", when, said, want)
		}
		for _, s := range said {
			if !strings.Contains(s, addr) || !strings.Contains(s, "not found") {
				t.Errorf("%s: logged %q, want the address and the error", when, s)
			}
			if len(infos) != 0 {
				t.Errorf("%s: listed %+v, and logged that it left it out", when, infos)
			}
		}
	}
	online := func(transport string) func(*fakeADB) {
		return func(f *fakeADB) { f.devices = []string{addr + "\tdevice transport_id:" + transport} }
	}
	f.set(online("3"))
	list("first listed", 1)
	list("listed again", 0)
	f.set(func(f *fakeADB) { f.devices = nil })
	list("gone", 0)
	f.set(online("3"))
	list("back", 1)
	f.set(func(f *fakeADB) { f.props = map[string]string{addr: props} })
	list("answered", 0)
	// Connected again, and its phone does not answer this time.
	f.set(func(f *fakeADB) { f.props = map[string]string{} })
	f.set(online("4"))
	list("connected again", 1)
}

// TestUnreadNames: List says when a name is only what adb says of the
// connection, its serial or the model code, as the phone was not asked or
// did not answer.
func TestUnreadNames(t *testing.T) {
	const (
		serial = "R58M30ABCDE"
		named  = "adb-" + serial + "-kIY2HE" + connectSuffix
		props  = "SM-A127F\n13\n33\nMia's phone\n" + serial + "\npinky-boot=" + serial + "\npinky-booted=1\n"
		about  = " product:a12s model:SM_A127F device:a12s transport_id:2"
	)
	for _, tc := range []struct {
		device, answers string
		name            string
		unread          bool
	}{
		{serial + "\tdevice usb:1-1" + about, props, "Mia's phone", false},
		{named + "\tdevice" + about, props, "Mia's phone", false},
		{serial + "\tunauthorized usb:1-1 transport_id:2", "", serial, true},
		{named + "\toffline" + about, "", "SM A127F", true},
		{serial + "\tdevice usb:1-1" + about, strings.Replace(props, "booted=1", "booted=", 1), "SM A127F", true},
	} {
		f, p := newFakeADB(t)
		f.set(func(f *fakeADB) {
			f.devices = []string{tc.device}
			f.props = map[string]string{serial: tc.answers, named: tc.answers}
		})
		infos, err := p.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(infos) != 1 || infos[0].ID != serial || infos[0].Name != tc.name || infos[0].Unread != tc.unread {
			t.Errorf("%s: listed %+v, want %q, unread %v", tc.device, infos, tc.name, tc.unread)
		}
	}
}
