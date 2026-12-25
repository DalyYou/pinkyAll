package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestNoticeForApproval checks which needs get a system notification. Where
// the floating panel stays over the other windows, only an unlock card does.
// Where it cannot, as on GNOME, an approval does too: once, not while the
// main window is in front, and only until it is answered.
func TestNoticeForApproval(t *testing.T) {
	pay := gateway.NeedView{ID: "pay", Kind: gateway.NeedApproval, DeviceID: "pixel-9", Title: "Pay $12.80?"}
	del := gateway.NeedView{ID: "del", Kind: gateway.NeedApproval, DeviceID: "pixel-9", Title: "Delete a group?"}
	unlock := gateway.NeedView{ID: "unlock", Kind: gateway.NeedUnlock, DeviceID: "iphone-17"}
	for _, c := range []struct {
		name   string
		floats bool
		want   []string
	}{{"floats", true, []string{"+unlock"}}, {"a window like any other", false, []string{"+pay", "+unlock"}}} {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, fakeapi.OnePhone)
			ta.floats = c.floats
			var got []string
			ta.sendNotice = func(o mygo.NotificationOptions) func() {
				got = append(got, "+"+o.ID)
				return func() { got = append(got, "-"+o.ID) }
			}
			needs := func(n ...gateway.NeedView) { ta.setNeeds(n) }
			needs(pay, unlock)
			needs(pay, unlock)
			if !slices.Equal(got, c.want) {
				t.Fatalf("notifications %q, want %q", got, c.want)
			}
			ta.focused = true
			needs(pay, unlock, del)
			if !slices.Equal(got, c.want) {
				t.Errorf("with the main window in front: %q, want no more", got)
			}
			needs(del)
			back := got[len(c.want):]
			slices.Sort(back)
			var want []string
			for _, id := range c.want {
				want = append(want, "-"+id[1:])
			}
			if !slices.Equal(back, want) {
				t.Errorf("after they were answered: %q, want %q", back, want)
			}
		})
	}
}

// TestNoticeForEachUnlock checks that a phone that locks again gets another
// notification: its unlock card has the same id as the last one.
func TestNoticeForEachUnlock(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	var got []string
	ta.sendNotice = func(o mygo.NotificationOptions) func() {
		got = append(got, "+"+o.ID)
		return func() { got = append(got, "-"+o.ID) }
	}
	unlock := gateway.NeedView{ID: "unlock:iphone-17", Kind: gateway.NeedUnlock, DeviceID: "iphone-17"}
	for range 2 {
		ta.setNeeds([]gateway.NeedView{unlock})
		ta.setNeeds(nil)
	}
	if want := []string{"+unlock:iphone-17", "-unlock:iphone-17", "+unlock:iphone-17", "-unlock:iphone-17"}; !slices.Equal(got, want) {
		t.Errorf("notifications %q, want %q", got, want)
	}
}

// TestOpenNeedShowsThatApproval checks that a click on an approval's
// notification, or on its row in the flyout, brings the floating panel up
// with that approval, not with the first one, which Return would allow.
func TestOpenNeedShowsThatApproval(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.waitFor(t, "two approvals", func() bool { return len(ta.approvals()) == 2 })
	for _, i := range []int{1, 0} {
		want := ta.approvals()[i]
		ta.openNeed(want.ID)
		if got, _, _ := ta.panelShows(); got.ID != want.ID {
			t.Errorf("the panel shows %q, want %q", got.Title, want.Title)
		}
	}
}
