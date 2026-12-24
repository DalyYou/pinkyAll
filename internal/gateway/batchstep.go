package gateway

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/policy"
	"github.com/DIYgod/pinky/internal/screen"
)

// A phone_batch step can decide by the screen it starts from, so that an
// agent sure of what comes next need not stop to read the screen and decide
// (GitHub issue #277):
//
//   - find names the element a tap, type, swipe, pinch or drag acts on by
//     its text instead of by ref (findTarget);
//   - a condition (if_shown, if_not_shown, if_on, if_off) runs the step
//     only when the screen meets it, and skips it otherwise (stepGate);
//   - a swipe with until swipes again until the text shows (swipeUntil);
//   - wait_for waits as phone_wait_for does (waitStep).
//
// Text matches as phone_wait_for's does (containsText), against the labels
// of the elements in the read the step starts from. Every input still runs
// through act, one at a time: the rules, approvals, history, Stop and the
// person taking over treat it as any other step's.

// defaultUntilSwipes is how many times a swipe with until swipes at most
// when it does not say (max_swipes).
const defaultUntilSwipes = 10

// Cond is a phone_batch step's condition. At most one of its texts is set.
type Cond struct {
	// Shown runs the step when an element's label on the screen shows the
	// text, NotShown when none does.
	Shown, NotShown string
	// On runs the step when the switch labelled with the text is on
	// (checked), Off when it is off.
	On, Off string
}

// count is how many of the condition's texts are set.
func (c Cond) count() int {
	n := 0
	for _, s := range []string{c.Shown, c.NotShown, c.On, c.Off} {
		if s != "" {
			n++
		}
	}
	return n
}

// stepRoles are the roles a step's find may narrow its match to.
var stepRoles = []string{screen.RoleButton, screen.RoleInput, screen.RoleText, screen.RoleImage, screen.RoleList,
	screen.RoleSwitch, screen.RoleCheckbox, screen.RoleTab, screen.RoleLink, screen.RoleOther}

// RoleNames lists the roles a phone_batch step's find may narrow to.
func RoleNames() []string { return slices.Clone(stepRoles) }

// batchOnly reports whether the action uses what only a phone_batch step
// takes.
func (a Action) batchOnly() bool {
	return a.Tool == "wait_for" || a.Find != "" || a.Role != "" || a.If.count() > 0 || a.Until != "" || a.MaxSwipes != 0 ||
		len(a.Any) > 0 || a.Gone || a.Area != nil || a.TimeoutMS != 0
}

// checkStep checks the arguments that only a phone_batch step takes; check
// calls it first.
func (a Action) checkStep() *Result {
	bad := func(format string, args ...any) *Result { return errResult(ErrInvalidArgument, format, args...) }
	blank := func(s string) bool { return s != "" && strings.TrimSpace(s) == "" }
	switch {
	case a.If.count() > 1:
		return bad("a step takes one condition: if_shown, if_not_shown, if_on or if_off.")
	case blank(a.Find), blank(a.Until), blank(a.If.Shown), blank(a.If.NotShown), blank(a.If.On), blank(a.If.Off):
		return bad("find, until and the conditions need a text that is not blank.")
	case a.Role != "" && a.Find == "":
		return bad("role goes with find.")
	case a.Role != "" && !slices.Contains(stepRoles, a.Role):
		return bad("unknown role %q; use one of %s.", a.Role, strings.Join(stepRoles, ", "))
	case a.Tool != "swipe" && (a.Until != "" || a.MaxSwipes != 0):
		return bad("until and max_swipes go with swipe steps only.")
	case a.MaxSwipes != 0 && a.Until == "":
		return bad("max_swipes goes with until.")
	case a.MaxSwipes < 0 || a.MaxSwipes > MaxUntilSwipes:
		return bad("max_swipes must be between 1 and %d.", MaxUntilSwipes)
	case a.Tool != "wait_for" && (len(a.Any) > 0 || a.Gone || a.Area != nil || a.TimeoutMS != 0):
		return bad("any, gone, area and timeout_ms go with wait_for steps only.")
	}
	if a.Find == "" {
		return nil
	}
	switch {
	case a.Tool != "tap" && a.Tool != "type" && a.Tool != "swipe" && a.Tool != "pinch" && a.Tool != "drag":
		return bad("find goes with tap, type, swipe, pinch and drag steps.")
	case a.Ref > 0:
		return bad("a step takes find or ref, not both.")
	case a.Point != nil:
		return bad("a step takes find or x and y, not both.")
	case a.Tool == "drag" && a.From != nil:
		return bad("a drag step takes find or from, not both.")
	case a.Tool == "swipe" && a.Direction == "":
		return bad("a swipe step with find needs a direction: it swipes in the element it finds.")
	}
	return nil
}

// trimmed returns the step with the texts it looks for on the screen
// trimmed, once check has refused blank ones: a space at either end would
// keep a whole word from matching.
func (a Action) trimmed() Action {
	t := strings.TrimSpace
	a.Find, a.Until = t(a.Find), t(a.Until)
	a.If = Cond{Shown: t(a.If.Shown), NotShown: t(a.If.NotShown), On: t(a.If.On), Off: t(a.If.Off)}
	return a
}

// waitRequest is a wait_for step as phone_wait_for's request.
func (a Action) waitRequest(c Call) WaitForRequest {
	return WaitForRequest{Call: c, Text: a.Text, Any: a.Any, Gone: a.Gone, Area: a.Area, TimeoutMS: a.TimeoutMS}
}

// matchElements returns the elements of view whose label shows text, as
// phone_wait_for matches it (containsText), of role unless that is "".
// Never one that stands in for what Pinky hid (Element.Hidden). Text read
// from the screen's picture that lies on a matching element of the tree is
// that element's text read again and does not count twice.
func matchElements(view *screen.Screen, text, role string) []screen.Element {
	var tree, ocr []screen.Element
	for _, e := range view.Elements {
		if e.Hidden || (role != "" && e.Role != role) || !containsText(e.Label, text) {
			continue
		}
		if e.Source == screen.SourceOCR {
			ocr = append(ocr, e)
		} else {
			tree = append(tree, e)
		}
	}
	hits := tree
	for _, o := range ocr {
		on := false
		for _, t := range tree {
			if !o.Bounds.Empty() && t.Bounds.Contains(o.Bounds.Center()) {
				on = true
				break
			}
		}
		if !on {
			hits = append(hits, o)
		}
	}
	return hits
}

// hitList lists elements as the agent reads them, the first ten.
func hitList(hits []screen.Element) string {
	var lines []string
	for i, e := range hits {
		if i == 10 {
			lines = append(lines, fmt.Sprintf("and %d more", len(hits)-i))
			break
		}
		lines = append(lines, e.Line())
	}
	return strings.Join(lines, "; ")
}

// findTarget finds the element a step names by its text (Action.Find) on
// the screen it starts from, and returns the step with that element's ref,
// or, for text read from the screen's picture, which has no ref, with its
// centre as the tap's or pinch's point or the drag's from. When no element
// matches, or several do, it refuses the step: Pinky does not pick one for
// the agent. byRef then resolves the ref as for any step.
func (g *Gateway) findTarget(l *lease, a Action, cur *screen.Screen) (Action, *Result) {
	a.Ref, a.Point = 0, nil
	if a.Tool == "drag" {
		a.From = nil
	}
	view, rule := g.agentView(l, cur)
	if rule != "" {
		return a, g.attachScreen(l, blockedAppResult(rule), cur)
	}
	what := "“" + a.Find + "”"
	if a.Role != "" {
		what += " with role " + a.Role
	}
	hits := matchElements(view, a.Find, a.Role)
	switch {
	case len(hits) == 0:
		return a, g.attachScreen(l, errResult(ErrNotFound, "No element labelled %s is on the screen. Nothing was done.", what), cur)
	case len(hits) > 1:
		return a, g.attachScreen(l, errResult(ErrInvalidArgument,
			"%d elements labelled %s are on the screen, so Pinky did not pick one. Nothing was done. "+
				"Narrow find with role or a longer text, or use the ref: %s.", len(hits), what, hitList(hits)), cur)
	}
	e := hits[0]
	if e.Ref > 0 {
		a.Ref = e.Ref
		return a, nil
	}
	if e.Bounds.Empty() {
		return a, g.attachScreen(l, errResult(ErrNotFound,
			"%s is text read from the screen's picture without a place on it. Nothing was done.", what), cur)
	}
	pt := e.Bounds.Center()
	switch a.Tool {
	case "tap", "pinch":
		a.Point = &pt
	case "drag":
		a.From = &pt
	default:
		return a, g.attachScreen(l, errResult(ErrNotFound,
			"%s is text read from the screen's picture (%s), which has no ref; a %s step needs an element with one. Nothing was done.",
			what, e.Line(), a.Tool), cur)
	}
	return a, nil
}

// prepareStep is prepare for a step that may name its element by text: it
// finds the element first (findTarget) and returns the step with it, which
// the action then runs and history keeps.
func (g *Gateway) prepareStep(ctx context.Context, l *lease, a Action, cur *screen.Screen) (Action, *prep, *Result) {
	if a.Find == "" {
		p, res := g.prepare(ctx, l, a, cur)
		return a, p, res
	}
	found, res := g.findTarget(l, a, cur)
	if res != nil {
		// The field is not known, so the text typed may be a password, as
		// for a type refused before the screen is read; and with a passcode
		// keypad on the screen that the person cannot see, the text a touch
		// looked for may be a digit of their passcode.
		p := &prep{secret: a.Tool == "type"}
		if pressesKey(a) {
			_, p.secret = policy.HiddenKeypad(cur)
		}
		return found, p, res
	}
	p, res := g.prepare(ctx, l, found, cur)
	return found, p, res
}

// condNotMet checks a step's condition on view, the screen it starts from
// as the agent sees it. It returns why the step is skipped, "" when the
// condition holds, or a result when it cannot be checked: no switch, or
// more than one, has the label it names.
func condNotMet(a Action, view *screen.Screen) (string, *Result) {
	c := a.If
	switch {
	case c.Shown != "":
		if screenShows(view, nil, []string{c.Shown}, nil) == "" {
			return fmt.Sprintf("“%s” is not on the screen.", c.Shown), nil
		}
	case c.NotShown != "":
		if screenShows(view, nil, []string{c.NotShown}, nil) != "" {
			return fmt.Sprintf("“%s” is on the screen.", c.NotShown), nil
		}
	case c.On != "" || c.Off != "":
		name := c.On + c.Off
		hits := matchElements(view, name, screen.RoleSwitch)
		switch {
		case len(hits) == 0:
			return "", errResult(ErrNotFound,
				"No switch labelled “%s” is on the screen, so the step's condition cannot be checked. Nothing was done.", name)
		case len(hits) > 1:
			return "", errResult(ErrInvalidArgument,
				"%d switches labelled “%s” are on the screen, so the step's condition cannot be checked. Nothing was done. "+
					"Name one with a longer text: %s.", len(hits), name, hitList(hits))
		}
		sw := hits[0]
		on := sw.Has(screen.StateChecked)
		if on == (c.On != "") {
			return "", nil
		}
		state := "off"
		if on {
			state = "on"
		}
		return fmt.Sprintf("the switch [%d] “%s” is %s.", sw.Ref, sw.Label, state), nil
	}
	return "", nil
}

// condHolds reports whether a step's condition holds on cur. A step the
// person approved runs only while it still does, as when they were asked.
func (g *Gateway) condHolds(l *lease, a Action, cur *screen.Screen) bool {
	if a.If.count() == 0 {
		return true
	}
	view, rule := g.agentView(l, cur)
	if rule != "" {
		return false
	}
	why, res := condNotMet(a, view)
	return why == "" && res == nil
}

// stepGate checks a phone_batch step's condition, and whether the text a
// swipe with until swipes for shows already, on cur, the screen the step
// starts from. It returns nil when the step goes on, or else its result:
// skipped, settled without a swipe, or refused because the condition
// cannot be checked. Neither does anything on the phone, so history keeps
// no step for them.
func (g *Gateway) stepGate(l *lease, a Action, cur *screen.Screen) *Result {
	if a.If.count() == 0 && a.Until == "" {
		return nil
	}
	view, rule := g.agentView(l, cur)
	if rule != "" {
		if a.If.count() == 0 {
			return nil // prepare refuses the swipe
		}
		return g.attachScreen(l, &Result{Status: StatusBlocked, Rule: rule, Message: fmt.Sprintf(
			"The foreground app is blocked by the rule %q, so Pinky hides it and cannot check the step's condition. "+
				"Nothing was done. Press home or launch another app.", rule)}, cur)
	}
	if a.If.count() > 0 {
		why, res := condNotMet(a, view)
		if res != nil {
			return g.attachScreen(l, res, cur)
		}
		if why != "" {
			g.keepAfter(l, cur)
			return g.attachScreen(l, &Result{Status: StatusSettled, Skipped: true, Message: "Skipped: " + why}, cur)
		}
	}
	if shown, _ := untilShows(view, a.Until); shown {
		g.keepAfter(l, cur)
		matched := true
		return g.attachScreen(l, &Result{Status: StatusSettled, Matched: &matched,
			Message: fmt.Sprintf("“%s” is on the screen already, so it did not swipe.", a.Until)}, cur)
	}
	return nil
}

// untilShows reports whether s shows text to a swipe with until. An
// element without a position does not count while the read places others:
// an iPhone's read through the accessibility inspector lists the rows
// scrolled out of view too, and places those whose text OCR finds on the
// screen (unplacedAppleNote). listed is set when only such an element has
// the text. A read that places none tells nothing of what is in view, and
// the text counts wherever it is.
func untilShows(s *screen.Screen, text string) (shown, listed bool) {
	places := false
	for _, e := range s.Elements {
		ocr := e.Source == screen.SourceOCR
		places = places || (!ocr && !e.Bounds.Empty())
		if !containsText(e.Label, text) {
			continue
		}
		if ocr || !e.Bounds.Empty() {
			return true, false
		}
		listed = true
	}
	if !places {
		return listed, false
	}
	return false, listed
}

// keepAfter lets the next phone_batch step start from cur, which a step
// read and did not act on, as it would from the read after an action
// (startScreen).
func (g *Gateway) keepAfter(l *lease, cur *screen.Screen) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if l.after != cur && !l.dev.settleDue.After(time.Now()) {
		l.after, l.afterAt = cur, time.Now()
	}
}

// waitStep runs a wait_for step of phone_batch: phone_wait_for within the
// batch's call, whose budget the wait counts against and may cut short
// (Result.cut).
func (g *Gateway) waitStep(ctx context.Context, l *lease, c Call, a Action) *Result {
	if res := g.gate(l, "", false); res != nil {
		return g.finish(l, res)
	}
	g.readyScreen(ctx, l)
	if a.If.count() > 0 {
		cur, err := g.startScreen(ctx, l, c)
		if err != nil {
			return g.finish(l, g.readError(l, err))
		}
		if res := g.stepGate(l, a, cur); res != nil {
			return g.finish(l, res)
		}
	}
	req := a.waitRequest(c)
	res, cut := g.waitOn(ctx, l, req)
	if cut {
		_, timeout, _ := checkWait(req)
		res.cut = true
		res.Message = strings.TrimSpace(res.Message + fmt.Sprintf(" The call's %s ran out before the wait's %s did.",
			human(g.opt.CallBudget), human(timeout)))
	}
	return g.finish(l, res)
}

// swipeUntil runs a phone_batch swipe with until: it swipes until the text
// shows, MaxSwipes times at most. Each swipe is an action of its own
// through act, and counts against the call's budget as a step does: from
// the second on, a swipe starts only while the budget has room for one as
// long as the longest action so far, or minBatchStep. It ends without the
// text (Result.Matched false) when a swipe moves nothing (the end of the
// list), after MaxSwipes swipes, or when the budget is running out
// (Result.cut), and at the first swipe that does not settle. Its result is
// the last read, shown against the screen the step started from, with the
// events of every read on the way.
func (g *Gateway) swipeUntil(ctx context.Context, l *lease, c Call, a Action, longest *time.Duration) *Result {
	limit := a.MaxSwipes
	if limit == 0 {
		limit = defaultUntilSwipes
	}
	until := a.Until
	g.mu.Lock()
	base := l.baseline
	g.mu.Unlock()
	var evs []screen.Event
	var r *Result
	var unplaced string // the note on elements without a position of a read the step does not show
	swipes := 0
	found, listed, moved, cut := false, false, true, false
	for swipes < limit {
		if left, ok := budgetLeft(ctx); swipes > 0 && ok && left < max(*longest, minBatchStep) {
			cut = true
			break
		}
		g.mu.Lock()
		before := l.baseline
		g.mu.Unlock()
		start := time.Now()
		r = g.finish(l, g.act(ctx, l, c, a))
		*longest = max(*longest, time.Since(start))
		if r.unplaced != "" {
			unplaced = r.unplaced
		}
		if swipes == 0 {
			// The condition, the text already there and the approval_id are
			// for the first swipe only.
			a.If, a.Until, a.MaxSwipes, a.ApprovalID = Cond{}, "", 0, ""
			c.ApprovalID, c.reuse = "", true
			if r.Skipped || r.Matched != nil {
				return r
			}
		}
		if r.IsError() || r.Status != StatusSettled {
			if swipes > 0 {
				r.Message = strings.TrimSpace(fmt.Sprintf("%s without “%s” appearing; then swipe %d: %s",
					swipedTimes(a, swipes), until, swipes+1, r.Message))
				g.swipesView(r, base, evs, unplaced)
			}
			return r
		}
		swipes++
		if r.Screen == nil {
			break
		}
		evs = append(evs, r.Screen.Events...)
		if found, listed = untilShows(r.Screen, until); found {
			break
		}
		if sameContent(before, r.Screen) {
			moved = false
			break
		}
	}
	var msg string
	switch {
	case found:
		msg = fmt.Sprintf("%s; “%s” is on the screen now.", swipedTimes(a, swipes), until)
	case cut:
		msg = fmt.Sprintf("%s; “%s” has not appeared yet.", swipedTimes(a, swipes), until)
	case !moved:
		msg = fmt.Sprintf("%s; the last swipe moved nothing, so the list seems to end there, and “%s” has not appeared.",
			swipedTimes(a, swipes), until)
	default:
		msg = fmt.Sprintf("%s, the most this step allows; “%s” has not appeared.", swipedTimes(a, swipes), until)
	}
	if listed {
		msg += " The read lists it without a position: it is out of view, or shows without its text, as an icon does."
	}
	r.Message = strings.TrimSpace(msg + " " + r.Message)
	r.Matched = &found
	r.cut = cut
	g.swipesView(r, base, evs, unplaced)
	return r
}

// swipedTimes says how often a swipe with until swiped: "Swiped up 3 times".
func swipedTimes(a Action, n int) string {
	s := "Swiped"
	if a.Direction != "" {
		s += " " + a.Direction
	}
	if n == 1 {
		return s + " once"
	}
	return fmt.Sprintf("%s %d times", s, n)
}

// swipesView shows the last read of a swipe with until against base, the
// screen the agent had before the step, with evs, the events of every read
// on the way: the reads between them were never shown. unplaced is the
// note on elements without a position that went with one of those reads
// (Result.unplaced), which the last needs as long as it lists any.
func (g *Gateway) swipesView(r *Result, base *screen.Screen, evs []screen.Event, unplaced string) {
	if r.Screen == nil {
		return
	}
	s := *r.Screen
	s.Events = evs
	r.Screen = &s
	r.Diff, r.Full = nil, false
	if lines, full := screen.Diff(base, &s); full {
		r.Full = true
	} else {
		r.Diff = lines
	}
	if r.unplaced == "" && unplaced != "" && hasUnplaced(&s) {
		r.Message, r.unplaced = joinNote(r.Message, unplaced), unplaced
	}
}

// sameContent reports whether two reads show the same elements in the same
// places, the status bar aside: a swipe from one to the other moved
// nothing.
func sameContent(a, b *screen.Screen) bool {
	if a == nil || b == nil || a.Header() != b.Header() {
		return false
	}
	lines := func(s *screen.Screen) []string {
		var out []string
		for _, e := range s.Elements {
			if inStatusBar(s, e) || (e.Source == screen.SourceOCR && ocrInStatusBar(s, e)) {
				continue
			}
			out = append(out, e.Line())
		}
		return out
	}
	return slices.Equal(lines(a), lines(b))
}
