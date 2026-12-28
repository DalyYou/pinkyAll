package ios

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/DIYgod/pinky/internal/screen"
)

// xcTypes maps XCUIElementType names, as WDA writes them, to their numbers.
var xcTypes = map[string]int{
	"Any": 0, "Other": 1, "Application": 2, "Group": 3, "Window": 4, "Sheet": 5,
	"Drawer": 6, "Alert": 7, "Dialog": 8, "Button": 9, "RadioButton": 10,
	"RadioGroup": 11, "CheckBox": 12, "DisclosureTriangle": 13, "PopUpButton": 14,
	"ComboBox": 15, "MenuButton": 16, "ToolbarButton": 17, "Popover": 18,
	"Keyboard": 19, "Key": 20, "NavigationBar": 21, "TabBar": 22, "TabGroup": 23,
	"Toolbar": 24, "StatusBar": 25, "Table": 26, "TableRow": 27, "TableColumn": 28,
	"Outline": 29, "OutlineRow": 30, "Browser": 31, "CollectionView": 32,
	"Slider": 33, "PageIndicator": 34, "ProgressIndicator": 35,
	"ActivityIndicator": 36, "SegmentedControl": 37, "Picker": 38,
	"PickerWheel": 39, "Switch": 40, "Toggle": 41, "Link": 42, "Image": 43,
	"Icon": 44, "SearchField": 45, "ScrollView": 46, "ScrollBar": 47,
	"StaticText": 48, "TextField": 49, "SecureTextField": 50, "DatePicker": 51,
	"TextView": 52, "Menu": 53, "MenuItem": 54, "MenuBar": 55, "MenuBarItem": 56,
	"Map": 57, "WebView": 58, "IncrementArrow": 59, "DecrementArrow": 60,
	"Timeline": 61, "RatingIndicator": 62, "ValueIndicator": 63,
	"SplitGroup": 64, "Splitter": 65, "RelevanceIndicator": 66, "ColorWell": 67,
	"HelpTag": 68, "Matte": 69, "DockItem": 70, "Ruler": 71, "RulerMarker": 72,
	"Grid": 73, "LevelIndicator": 74, "Cell": 75, "LayoutArea": 76,
	"LayoutItem": 77, "Handle": 78, "Stepper": 79, "Tab": 80, "TouchBar": 81,
	"StatusItem": 82,
}

const xcStatusBar = 25

// wdaTraitBits maps the trait names in WDA's "traits" string to
// UIAccessibilityTraits bits.
var wdaTraitBits = map[string]uint64{
	"Button":      traitButton,
	"Link":        traitLink,
	"Image":       traitImage,
	"Selected":    traitSelected,
	"PlaysSound":  traitPlaysSound,
	"KeyboardKey": traitKeyboardKey,
	"StaticText":  traitStaticText,
	"NotEnabled":  traitNotEnabled,
	"SearchField": traitSearchField,
	"TabBar":      traitTabBar,
	"Header":      traitHeader,
}

func wdaTraits(s string) uint64 {
	var bits uint64
	for _, name := range strings.Split(s, ",") {
		bits |= wdaTraitBits[strings.TrimSpace(name)]
	}
	return bits
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// wdaValue turns WDA's value, a string or a number, into text.
func wdaValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	case bool:
		if x {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprint(x)
	}
}

// raxFromWDA describes a WDA node the way the remoteAXService path does, so
// both paths share their roles and labels.
func raxFromWDA(n *wdaNode) raxElement {
	e := raxElement{
		Label:       strings.TrimSpace(strOr(n.Label)),
		Value:       wdaValue(n.Value),
		Placeholder: strOr(n.Placeholder),
		Ident:       strOr(n.Identifier),
		Frame:       axpRect{X: n.Rect.X, Y: n.Rect.Y, W: n.Rect.Width, H: n.Rect.Height},
		HasFrame:    n.Rect.Width > 0 && n.Rect.Height > 0,
		Type:        xcTypes[n.Type],
		Traits:      wdaTraits(n.Traits),
		Enabled:     n.Enabled == nil || bool(*n.Enabled),
		Focused:     bool(n.Focused),
		Selected:    bool(n.Selected),
		Visible:     bool(n.Visible),
		Children:    len(n.Children),
	}
	// WDA repeats the label as the value of static texts.
	if e.Type == xcStaticText && e.Value == e.Label {
		e.Value = ""
	}
	// An identifier that only repeats the label says nothing.
	if e.Ident == e.Label {
		e.Ident = ""
	}
	return e
}

// wdaIsElement reports whether an agent sees the node: an accessibility
// element on screen, or a text field or switch that its app forgot to mark
// as one. Containers such as cells are left out: the accessibility element
// inside carries their label (a Settings row is a Cell holding a Button
// labelled with the row's title).
func wdaIsElement(accessible bool, e raxElement) bool {
	if !e.Visible || !e.HasFrame {
		return false
	}
	if accessible {
		return true
	}
	switch e.Type {
	case xcTextField, xcSecureTextField, xcSearchField, xcTextView, xcSwitch, xcToggle:
		return true
	case xcButton, xcLink:
		return e.Label != ""
	}
	return false
}

// wdaAccessible reports whether WDA's node is an accessibility element.
// WDA's isAccessible also counts a cell that is not one when its first
// child is (isWDAccessible), and that child counts too. On the iPhone 17e
// Simulator (iOS 27.0, WDA 16.15.3, 2026-12-04), every item of a menu
// (Preview's New Document menu, Safari's menu for a file input) is a Cell
// with no label, not an accessibility element in XCTest's own flag, whose
// first child is the item's Button of the same frame: each item was listed
// twice, once as button "". Such a cell is left out when that child says
// what the item is; one whose child carries no label still stands for it.
func wdaAccessible(n *wdaNode, typ int) bool {
	if typ == xcCell && n.Native != nil && !bool(*n.Native) && strings.TrimSpace(strOr(n.Label)) == "" && len(n.Children) > 0 {
		first := &n.Children[0]
		if first.Accessible && first.Visible && strings.TrimSpace(strOr(first.Label)) != "" {
			return false
		}
	}
	return bool(n.Accessible)
}

// XCUIElementType numbers of the bars content scrolls under.
const (
	xcNavigationBar = 21
	xcToolbar       = 24
)

// xcWebView is the XCUIElementType of a web view, which holds a page's
// elements.
const xcWebView = 58

// wdaScreenElements flattens WDA's page source into Pinky's elements, in
// pixels, in the tree's order (which is reading order). The keyboard's keys
// only mark the keyboard as shown, and the status bar is left out, as on the
// iOS 27 path. The keyboard is a Keyboard node, or keys of iOS's own
// keyboard with no such node over them (systemKeys); its frame is the
// node's, or the box of those keys.
//
// Two things WDA lists that a person does not see as separate (GitHub
// issue #7, WeChat's chat list): a text inside an element whose label
// already says it (a cell that is one accessibility element, whose labels
// XCTest still lists), and elements scrolled under the navigation bar, a
// tab bar, a toolbar, the status bar or the keyboard, which WDA counts as
// visible. The texts are left out; covered elements too, unless a good part
// of them shows, as on the iOS 27 path (unoccluded). Elements in scroll
// areas keep only the part of them the area shows and the app's own bars
// and buttons leave uncovered, as on the iOS 27 path too (inScrollAreas,
// GitHub issue #267).
//
// A web view WDA calls not visible is left out with its page. While an app
// shows a menu or a sheet over a page, XCTest calls the app's own views
// under it not visible, the web view and the toolbar included, but not the
// page's elements, which WebKit's content process describes: on the iPhone
// 17e Simulator (iOS 27.0, WDA 16.15.3, 2026-12-04) Safari's menu for a
// file input and the file picker it opens left the page's elements listed
// as visible, under the menu and the picker.
//
// app begins every element's path (wdaTreeApp).
func wdaScreenElements(root *wdaNode, scale float64, w, h int, app string) ([]screen.Element, bool, screen.Rect) {
	return wdaElementsIn(root, scale, w, h, screen.Rect{W: w, H: h}, app)
}

// wdaElementsIn is wdaScreenElements for an app that shows in win, its part
// of the screen: its bars are along the edges of win, and nothing of it
// shows outside, but for the windows that are the screen's (wda_window.go).
func wdaElementsIn(root *wdaNode, scale float64, w, h int, win screen.Rect, app string) ([]screen.Element, bool, screen.Rect) {
	clip := win // what the walk's node may show in
	rect := func(f axpRect) screen.Rect { return intersect(pixelRect(f, scale, w, h), clip) }
	// inWin is r from the corner of win, for the bars.
	inWin := func(r screen.Rect) screen.Rect {
		if !r.Empty() {
			r.X, r.Y = r.X-win.X, r.Y-win.Y
		}
		return r
	}
	var out []screen.Element
	var at []walkedEl // where each of out came from
	var areas []scrollArea
	var tops []topBar
	pos := 0           // the next node's position in the walk
	var kb screen.Rect // the keyboard's frame
	var over []occluder
	keyboard := false
	sys := wdaSystemKeys(root)
	var keys screen.Rect // the box of sys's keys on screen
	// area is the innermost scroll area n lies in, or -1, and bars its
	// containers no taller than a bar, outermost first.
	var walk func(n *wdaNode, path string, inKeyboard, inTabBar, inWeb bool, said string, depth, area int, bars []walkedBar)
	walk = func(n *wdaNode, path string, inKeyboard, inTabBar, inWeb bool, said string, depth, area int, bars []walkedBar) {
		if depth > 80 {
			return
		}
		if depth == 1 {
			clip = win
			if n.onScreen {
				clip = screen.Rect{W: w, H: h}
			}
		}
		me := pos
		pos++
		e := raxFromWDA(n)
		child := path
		if depth > 0 {
			child = path + "/" + xcName(e)
		}
		bar := screen.Rect{}
		if e.Visible && e.HasFrame && depth > 0 {
			bar = rect(e.Frame)
		}
		switch e.Type {
		case xcStatusBar:
			if !bar.Empty() && bar.H <= win.H/8 {
				over = append(over, occluder{r: bar})
			}
			return
		case xcKeyboard:
			inKeyboard = true
			if e.Visible {
				keyboard = true
				if !bar.Empty() {
					kb = union(kb, bar)
					over = append(over, occluder{r: bar})
				}
			}
		case xcTabBar:
			inTabBar = true
		case xcWebView:
			if !e.Visible {
				return // a page under a menu or a sheet (see above)
			}
			inWeb = true
		}
		if sys[n] && !inKeyboard {
			inKeyboard = true
			if e.Visible {
				keyboard = true
				keys = union(keys, bar)
			}
		}
		if isBar(e.Type, inWin(bar), win.H) {
			barPath, r := child, bar
			over = append(over, occluder{r: bar, member: func(el screen.Element) bool {
				return strings.HasPrefix(el.Path, barPath) || (el.Path == path && el.Bounds == r)
			}})
		}
		if isTopBar(e.Type, inWin(bar), win.H) {
			tops = append(tops, topBar{r: bar, area: area})
		}
		if depth > 0 && !inKeyboard && wdaIsElement(wdaAccessible(n, e.Type), e) {
			if r := rect(e.Frame); !r.Empty() {
				role, states := raxRole(e, inTabBar)
				label := raxLabel(e, role)
				switch {
				case role == screen.RoleText && said != "" && norm(label) != "" && strings.Contains(said, norm(label)):
					// Its element says it already.
				case label != "" || role != screen.RoleOther:
					out = append(out, screen.Element{
						Role: role, Label: label, Bounds: r, States: states,
						Source: screen.SourceTree, Path: path, ID: e.Ident, Content: raxContent(e, role), Hint: raxHint(e, role),
					})
					inner := slices.Clone(bars)
					slices.Reverse(inner)
					at = append(at, walkedEl{pos: me, area: area, web: inWeb, bars: inner, pad: tapReach(e.Type, scale)})
					if label != "" {
						said = norm(label)
					}
				}
			}
		}
		kidArea, kidBars := area, bars
		if !bar.Empty() && !inWeb && isScrollArea(e.Type) {
			kidArea = len(areas)
			areas = append(areas, scrollArea{r: bar, up: area})
		}
		switch {
		case bar.Empty():
		case bar.H <= win.H/4:
			kidBars = append(bars[:len(bars):len(bars)], walkedBar{pos: me, area: area, r: bar})
		default:
			kidBars = nil
		}
		for i := range n.Children {
			walk(&n.Children[i], child, inKeyboard, inTabBar, inWeb, said, depth+1, kidArea, kidBars)
		}
		if kidArea != area {
			areas[kidArea].end = pos
		}
	}
	walk(root, app, false, false, false, "", 0, -1, nil)
	if !keys.Empty() {
		kb = union(kb, keys)
		over = append(over, occluder{r: keys})
	}
	least := int(math.Round(minVisiblePoints * scale))
	out = inScrollAreas(out, at, areas, tops, win.H/4, least)
	return unoccluded(out, over, least), keyboard, kb
}

// wdaTreeApp names the app a tree is of, from the tree alone, to begin its
// elements' paths, which refs are keyed by: the label of its root, the
// application element (empty for SpringBoard). Not the app GET
// /wda/activeAppInfo names: WDA answers that request on its own, and while
// apps switch it may name another app than the tree's, or fail, and every
// ref of a screen that did not change would change with it (field report,
// an iPad on iPadOS 26, 2026-11-26).
func wdaTreeApp(root *wdaNode) string {
	return "app:" + strings.TrimSpace(strOr(root.Label))
}

// isBar reports whether a node is a bar that content scrolls under: a
// navigation bar along the top, or a tab bar or toolbar along the bottom,
// no taller than a quarter of the screen.
func isBar(typ int, r screen.Rect, h int) bool {
	if r.Empty() || r.H > h/4 {
		return false
	}
	switch typ {
	case xcNavigationBar:
		return r.Y < h/4
	case xcTabBar, xcToolbar:
		return r.Y+r.H > h*3/4
	}
	return false
}
