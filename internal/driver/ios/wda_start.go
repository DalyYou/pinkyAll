package ios

import (
	"context"
	"time"

	"github.com/DIYgod/pinky/internal/screen"
)

// An app that has just come to the front can list nothing yet. On the
// iPhone 17e Simulator (iOS 27.0, WebDriverAgent 16.15.3, 2026-12-04),
// phone_launch of Preview, which was not running: WDA's activate returned
// after 3.3 to 5.3 s with the app's launch screen in front, one flat gray,
// settling took that still picture 0.5 s later, and the read found the
// app's tree with only containers (Application, Window and twelve Others,
// none with a label or an accessibility element): no element, and OCR read
// only the status bar. Trees asked for in the next second came in 60 ms and
// were the same; the next took 2.4 to 2.8 s and held Preview's first
// screen, 13 elements, 3.2 to 3.9 s after the first read (four launches).
// An app started by a tap on its icon, or opened in another language
// (LaunchLocale quits it first), comes up the same way.
//
// An app can also come up with its own controls listed and its page still
// to come. On the same Simulator, phone_launch of a web link with Safari
// not running: WDA's /url returned in 0.1 s, the trees were the home
// screen's for 3.3 s, then Safari's, its toolbar listed and its web view
// holding a single node with no size and nothing in it for 0.7 to 2.1 s,
// until the page came (four launches; in one, the web view held a few more
// nodes for the last 0.35 s, which wdaPageToCome does not see). One read
// in six after phone_launch listed the toolbar alone. A blank page
// (about:blank) is not that: its web view holds nodes the size of the
// screen.
//
// So a read whose tree lists nothing, or holds a page still to come
// (wdaPageToCome), of an app the read before did not show (another app, or
// the same app in another process) and with the screen unlocked, asks for
// the tree again every wdaStartPoll for wdaStartWait, and waits for the
// last one it asked for wdaStartLate more, until one lists something and
// holds no page to come; then it reads the screen again, picture and all.
// An app that never lists anything, such as a game, or whose page never
// comes, costs one wait when it comes to the front, not one each read; a
// page that loads in an app already in front is not waited for here. The
// iOS 27 path waits for an app that lists nothing too (raxEmptyWait), not
// for a page.

var (
	// wdaStartWait is how long a read asks for the tree of an app that has
	// just come to the front and lists nothing.
	wdaStartWait = 3 * time.Second
	// wdaStartLate is how much longer it waits for the last tree it asked
	// for: an app's tree is slow while it draws its first screen.
	wdaStartLate = 3 * time.Second
	// wdaStartPoll is the pause between two of those trees.
	wdaStartPoll = 250 * time.Millisecond
)

// wdaSettleWait is the pause before a read that could not tell which app is
// on top of an iPad is made once more. For a moment after an app was opened,
// SpringBoard's cards do not tell yet (wda_front.go).
var wdaSettleWait = 300 * time.Millisecond

// unsettled reports whether a read names no app though WebDriverAgent named
// one: the app may still be coming up. In the app switcher it names
// SpringBoard.
func (d *WDADevice) unsettled(s *screen.Screen, named wdaApp) bool {
	return d.iPad() && s.App.ID == "" && !s.Locked && namesApp(named)
}

// awaitSettled waits wdaSettleWait, when ctx leaves the time for that and
// for another read twice as long as the last, which took took.
func awaitSettled(ctx context.Context, took time.Duration) bool {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < wdaSettleWait+2*took {
		return false
	}
	return sleepCtx(ctx, wdaSettleWait) == nil
}

// startingUp reports whether a read shows an app that may still be coming
// up: a whole tree that lists no element or holds a page still to come
// (root, the tree the read listed), the screen unlocked, and an app other
// than the home screen that the read before did not show in this process
// (before).
func (d *WDADevice) startingUp(s *screen.Screen, root *wdaNode, before wdaApp) bool {
	if s.Locked || s.TreeTooSlow || s.Partial || s.App.ID == "" || s.App.ID == springBoard {
		return false
	}
	if !wdaPageToCome(root) {
		for _, e := range s.Elements {
			if e.Source == screen.SourceTree {
				return false
			}
		}
	}
	now := d.trees.shown()
	return now.BundleID != "" && !sameProcess(now, before)
}

// wdaPageToCome reports whether a tree holds a page still to come: a web
// view WDA calls visible that holds nothing but nodes with no size and
// nothing in them, as Safari's did while it loaded its first page.
func wdaPageToCome(root *wdaNode) bool {
	var find func(n *wdaNode, depth int) bool
	find = func(n *wdaNode, depth int) bool {
		if depth > 80 {
			return false
		}
		if xcTypes[n.Type] == xcWebView && bool(n.Visible) && len(n.Children) > 0 {
			empty := true
			for i := range n.Children {
				c := &n.Children[i]
				if len(c.Children) > 0 || (c.Rect.Width > 0 && c.Rect.Height > 0) {
					empty = false
				}
			}
			if empty {
				return true
			}
		}
		for i := range n.Children {
			if find(&n.Children[i], depth+1) {
				return true
			}
		}
		return false
	}
	return root != nil && find(root, 0)
}

// sameProcess reports whether two of WDA's answers name one app in one
// process; a missing pid matches any.
func sameProcess(a, b wdaApp) bool {
	return a.BundleID == b.BundleID && (a.PID == 0 || b.PID == 0 || a.PID == b.PID)
}

// awaitStart waits for the tree in front to list an element and hold no
// page still to come: it asks for the tree every wdaStartPoll for
// wdaStartWait, and waits for the last one wdaStartLate more, all within
// half the time ctx has left, which the read after it needs. It reports
// whether the last tree it got listed something, for a read again to show.
// A tree it gave up on goes on, and the next read takes it unless an input
// went out since (tree).
func (d *WDADevice) awaitStart(ctx context.Context, app string) bool {
	start := time.Now()
	ask, end := start.Add(wdaStartWait), start.Add(wdaStartWait+wdaStartLate)
	if dl, ok := ctx.Deadline(); ok {
		if half := start.Add(dl.Sub(start) / 2); half.Before(end) {
			end = half
		}
	}
	wctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	lists, toCome := false, false
	for !lists || toCome {
		if sleepCtx(wctx, wdaStartPoll) != nil || time.Now().After(ask) {
			break
		}
		root, err := d.tree(wctx, wdaDepth)
		if err != nil {
			break
		}
		els, _, _ := d.elementsOf(root)
		lists, toCome = len(els) > 0, wdaPageToCome(root)
	}
	if d.log != nil {
		d.log.Info("iphone: waited for an app just come to the front", "device", d.info.ID, "app", app,
			"waited", time.Since(start).Round(time.Millisecond), "lists", lists, "page_to_come", toCome)
	}
	return lists
}
