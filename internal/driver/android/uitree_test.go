package android

import (
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/screen"
)

// Fixtures are hand-written in uiautomator's format; they are not dumps of
// real devices. {NAME} placeholders stand for non-ASCII test strings.
var fixtureText = strings.NewReplacer(
	"{SETTINGS}", "\u8bbe\u7f6e", // Settings
	"{DISPLAY}", "\u663e\u793a", // Display
	"{DARK}", "\u6df1\u8272\u4e3b\u9898", // Dark theme
	"{WIFI_ON}", "\u5df2\u8fde\u63a5", // Connected
	"{SEARCH}", "\u641c\u7d22\u8bbe\u7f6e", // Search settings
	"{DOT}", " \u00b7 ", // the separator of merged labels
)

func fixture(xml string) []byte {
	return []byte(fixtureText.Replace(xml))
}

const settingsFixture = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">
<node index="0" text="" resource-id="" class="android.widget.FrameLayout" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[0,0][1080,2340]">
 <node index="0" text="" resource-id="com.android.settings:id/search_action_bar" class="android.widget.LinearLayout" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[42,140][1038,282]">
  <node index="0" text="" resource-id="" class="android.widget.ImageView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[84,180][144,240]" />
  <node index="1" text="{SEARCH}" resource-id="com.android.settings:id/search_action_bar_title" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[180,180][600,240]" />
 </node>
 <node index="1" text="" resource-id="com.android.settings:id/recycler_view" class="androidx.recyclerview.widget.RecyclerView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="true" focused="false" scrollable="true" long-clickable="false" password="false" selected="false" bounds="[0,300][1080,2340]">
  <node index="0" text="" resource-id="" class="android.widget.LinearLayout" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[0,300][1080,500]">
   <node index="0" text="{DISPLAY}" resource-id="android:id/title" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[180,330][600,390]" />
   <node index="1" text="{DARK}" resource-id="android:id/summary" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[180,400][700,450]" />
  </node>
  <node index="1" text="" resource-id="" class="android.widget.LinearLayout" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[0,500][1080,700]">
   <node index="0" text="Wi-Fi" resource-id="android:id/title" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[180,530][600,590]" />
   <node index="1" text="{WIFI_ON}" resource-id="android:id/summary" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[180,600][700,650]" />
   <node index="2" text="" resource-id="android:id/switch_widget" class="android.widget.Switch" package="com.android.settings" content-desc="" checkable="true" checked="true" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[900,560][1020,640]" />
  </node>
  <node index="2" text="" resource-id="" class="android.widget.LinearLayout" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="true" enabled="false" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[0,700][1080,900]">
   <node index="0" text="Bluetooth" resource-id="android:id/title" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="false" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[180,730][600,790]" />
  </node>
  <node index="3" text="Off screen" resource-id="" class="android.widget.TextView" package="com.android.settings" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[0,2400][1080,2500]" />
 </node>
</node>
</hierarchy>UI hierchary dumped to: /dev/tty`

func TestParseUIDump(t *testing.T) {
	tree, err := parseUIDump(fixture(settingsFixture))
	if err != nil {
		t.Fatal(err)
	}
	if tree.Rotation != 0 || len(tree.Roots) != 1 || tree.Package() != "com.android.settings" {
		t.Fatalf("tree = %+v", tree)
	}
	root := tree.Roots[0]
	if len(root.Children) != 2 || root.Bounds != (screen.Rect{X: 0, Y: 0, W: 1080, H: 2340}) {
		t.Fatalf("root = %+v", root)
	}
	sw := root.Children[1].Children[1].Children[2]
	if sw.Class != "android.widget.Switch" || !sw.Checkable || !sw.Checked || sw.Clickable {
		t.Errorf("switch = %+v", sw)
	}

	if _, err := parseUIDump([]byte("ERROR: could not get idle state.")); err != errNoHierarchy {
		t.Errorf("no hierarchy: %v", err)
	}
	empty, err := parseUIDump([]byte(`<?xml version='1.0' ?><hierarchy rotation="1" />`))
	if err != nil || empty.Rotation != 1 || len(empty.Roots) != 0 {
		t.Errorf("empty = %+v, %v", empty, err)
	}
	// Control characters some apps put in text are dropped, not fatal.
	bad := []byte("<hierarchy rotation=\"0\"><node text=\"a\x01b\x00\" class=\"android.widget.TextView\" bounds=\"[0,0][10,10]\" /></hierarchy>")
	tr, err := parseUIDump(bad)
	if err != nil || tr.Roots[0].Text != "ab" {
		t.Errorf("sanitized = %+v, %v", tr, err)
	}
}

func lines(els []screen.Element) []string {
	var out []string
	for _, e := range els {
		out = append(out, e.Line())
	}
	return out
}

func TestConvertSettings(t *testing.T) {
	tree, err := parseUIDump(fixture(settingsFixture))
	if err != nil {
		t.Fatal(err)
	}
	els := convertTree(tree, 1080, 2340)
	got := strings.Join(lines(els), "\n")
	want := fixtureText.Replace(strings.Join([]string{
		`[0] button "{SEARCH}" @540,211`,
		`[0] list "recycler_view" @540,1320 scrollable`,
		`[0] button "{DISPLAY}{DOT}{DARK}" @540,400`,
		`[0] switch "Wi-Fi{DOT}{WIFI_ON}" @540,600 checked`,
		`[0] button "Bluetooth" @540,800 disabled`,
	}, "\n"))
	if got != want {
		t.Errorf("elements:\n%s\nwant:\n%s", got, want)
	}
	// Paths hold ancestor classes and ids, not the element itself.
	if els[2].Path != "FrameLayout/RecyclerView#recycler_view" {
		t.Errorf("path = %q", els[2].Path)
	}
	if els[0].ID != "com.android.settings:id/search_action_bar" {
		t.Errorf("id = %q", els[0].ID)
	}
	for _, e := range els {
		if e.Source != screen.SourceTree {
			t.Errorf("source = %q", e.Source)
		}
	}
}

const inputFixture = `<hierarchy rotation="0">
<node text="" class="android.widget.FrameLayout" package="org.example.notes" content-desc="" clickable="false" enabled="true" bounds="[0,0][1080,1920]">
 <node text="Search" hint="Search" resource-id="org.example.notes:id/query" class="android.widget.EditText" package="org.example.notes" content-desc="" clickable="true" focusable="true" focused="true" enabled="true" bounds="[40,100][1040,200]" />
 <node text="hello  world" hint="Title" resource-id="org.example.notes:id/title" class="android.widget.EditText" package="org.example.notes" content-desc="" clickable="true" focusable="true" enabled="true" bounds="[40,220][1040,320]" />
 <node text="&#8226;&#8226;&#8226;&#8226;" hint="Password" resource-id="org.example.notes:id/pw" class="android.widget.EditText" package="org.example.notes" content-desc="" clickable="true" focusable="true" password="true" enabled="true" bounds="[40,340][1040,440]" />
 <node text="" resource-id="org.example.notes:id/fab" class="com.google.android.material.floatingactionbutton.FloatingActionButton" package="org.example.notes" content-desc="New note" clickable="true" enabled="true" bounds="[880,1700][1040,1860]" />
 <node text="" resource-id="org.example.notes:id/menu" class="android.widget.ImageButton" package="org.example.notes" content-desc="" clickable="true" enabled="true" bounds="[980,20][1060,80]" />
 <node text="" resource-id="" class="android.widget.ImageView" package="org.example.notes" content-desc="Logo" clickable="false" enabled="true" bounds="[40,20][120,80]" />
 <node text="Done" resource-id="" class="android.widget.CheckBox" package="org.example.notes" content-desc="" checkable="true" checked="true" clickable="true" enabled="true" bounds="[40,500][400,560]" />
 <node text="Today" resource-id="" class="com.google.android.material.tabs.TabLayout$TabView" package="org.example.notes" content-desc="" clickable="true" selected="true" enabled="true" bounds="[0,600][540,700]" />
 <node text="" resource-id="" class="android.view.View" package="org.example.notes" content-desc="" clickable="false" enabled="true" bounds="[0,800][1080,900]" />
 <node text="Half off" resource-id="" class="android.widget.TextView" package="org.example.notes" content-desc="" clickable="false" enabled="true" bounds="[-100,950][100,1000]" />
</node>
</hierarchy>`

func TestConvertInputsAndRoles(t *testing.T) {
	tree, err := parseUIDump([]byte(inputFixture))
	if err != nil {
		t.Fatal(err)
	}
	els := convertTree(tree, 1080, 1920)
	got := strings.Join(lines(els), "\n")
	// Only typed text is content: not a hint, never a password.
	for i, want := range []string{"", "hello world", ""} {
		if els[i].Content != want {
			t.Errorf("%q: content %q, want %q", els[i].Label, els[i].Content, want)
		}
	}
	// The hint stays the field's name once text stands in its place.
	for i, want := range []string{"", "Title", ""} {
		if els[i].Hint != want {
			t.Errorf("%q: hint %q, want %q", els[i].Label, els[i].Hint, want)
		}
	}
	want := strings.Join([]string{
		`[0] input "Search" @540,150 focused editable`,    // empty field: its hint
		`[0] input "hello world" @540,270 editable`,       // content, whitespace collapsed
		`[0] input "Password" @540,390 editable password`, // never the content
		`[0] button "New note" @960,1780`,
		`[0] button "menu" @1020,50`, // only a resource id
		`[0] image "Logo" @80,50`,
		`[0] checkbox "Done" @220,530 checked`,
		`[0] tab "Today" @270,650 selected`,
		`[0] text "Half off" @50,975`, // clipped to the screen
	}, "\n")
	if got != want {
		t.Errorf("elements:\n%s\nwant:\n%s", got, want)
	}
}

// TestConvertInputsWithoutHints: a dump of Android 15 or earlier has no hint
// attribute, and an empty field's text is its hint. Nothing there counts as
// typed text, or the policy would take the hint of an empty one-time-code
// field for something the person wrote and let an agent type into it.
func TestConvertInputsWithoutHints(t *testing.T) {
	const dump = `<hierarchy rotation="0">
<node text="" class="android.widget.FrameLayout" package="org.example.shop" content-desc="" clickable="false" enabled="true" bounds="[0,0][1080,1920]">
 <node text="Verification code" resource-id="org.example.shop:id/input_1" class="android.widget.EditText" package="org.example.shop" content-desc="" clickable="true" focusable="true" focused="true" enabled="true" bounds="[40,100][1040,200]" />
 <node text="hello  world" resource-id="org.example.shop:id/note" class="android.widget.EditText" package="org.example.shop" content-desc="" clickable="true" focusable="true" enabled="true" bounds="[40,220][1040,320]" />
 <node text="Verification code" hint="Verification code" resource-id="org.example.shop:id/input_2" class="android.widget.EditText" package="org.example.shop" content-desc="" clickable="true" focusable="true" enabled="true" bounds="[40,340][1040,440]" />
 <node text="12" hint="Verification code" resource-id="org.example.shop:id/input_3" class="android.widget.EditText" package="org.example.shop" content-desc="" clickable="true" focusable="true" enabled="true" bounds="[40,460][1040,560]" />
</node>
</hierarchy>`
	tree, err := parseUIDump([]byte(dump))
	if err != nil {
		t.Fatal(err)
	}
	els := convertTree(tree, 1080, 1920)
	want := []struct{ label, content string }{
		{"Verification code", ""}, // no hint attribute: maybe the hint
		{"hello world", ""},       // no hint attribute: maybe typed, not known
		{"Verification code", ""}, // the hint, and the dump says so
		{"12", "12"},              // typed, and the dump says so
	}
	if len(els) != len(want) {
		t.Fatalf("%d elements, want %d: %q", len(els), len(want), lines(els))
	}
	for i, w := range want {
		if els[i].Label != w.label || els[i].Content != w.content {
			t.Errorf("field %d: label %q, content %q, want %q, %q", i, els[i].Label, els[i].Content, w.label, w.content)
		}
	}
}

func TestConvertMergeLimits(t *testing.T) {
	// A clickable container covering most of the screen keeps its children
	// separate, so a full-screen tap target does not swallow the page.
	big := `<hierarchy rotation="0"><node text="" class="android.widget.FrameLayout" package="p" clickable="true" enabled="true" bounds="[0,0][1000,1000]">
	<node text="One" class="android.widget.TextView" package="p" enabled="true" bounds="[0,0][100,100]" />
	<node text="Two" class="android.widget.TextView" package="p" enabled="true" bounds="[0,100][100,200]" />
	</node></hierarchy>`
	tree, _ := parseUIDump([]byte(big))
	got := lines(convertTree(tree, 1000, 1000))
	if len(got) != 3 || got[0] != `[0] button @500,500` {
		t.Errorf("big container: %q", got)
	}
	// A clickable row with a child that repeats its description drops the child.
	dup := `<hierarchy rotation="0"><node text="" content-desc="Camera" class="android.widget.FrameLayout" package="p" clickable="true" enabled="true" bounds="[0,0][100,100]">
	<node text="Camera" class="android.widget.TextView" package="p" enabled="true" bounds="[0,60][100,100]" />
	</node></hierarchy>`
	tree, _ = parseUIDump([]byte(dup))
	got = lines(convertTree(tree, 1000, 1000))
	if len(got) != 1 || got[0] != `[0] button "Camera" @50,50` {
		t.Errorf("duplicate child: %q", got)
	}
	// Long labels are cut.
	long := `<hierarchy rotation="0"><node text="` + strings.Repeat("word ", 100) + `" class="android.widget.TextView" package="p" enabled="true" bounds="[0,0][100,100]" /></hierarchy>`
	tree, _ = parseUIDump([]byte(long))
	els := convertTree(tree, 1000, 1000)
	if n := len([]rune(els[0].Label)); n != maxLabelRunes || !strings.HasSuffix(els[0].Label, "\u2026") {
		t.Errorf("long label has %d runes: %q", n, els[0].Label)
	}
}

// coverFixture is like a dump of CoverActivity in Pinky's input test app
// (android/inputtest) on Android 17, its list scrolled down 400 pixels: rows
// 11 and 12 lie under the floating Add button, and row 15 under the bottom
// bar with Draft and Post (GitHub issue #267). Unlike the companion's tree,
// the dump holds the views that are not important for accessibility, such
// as the bar's own, and from Android 16 on each node's drawing-order.
const coverFixture = `<hierarchy rotation="0">
<node class="android.widget.FrameLayout" package="app.pinky.inputtest" bounds="[0,0][1080,2400]" drawing-order="0">
 <node class="android.widget.FrameLayout" package="app.pinky.inputtest" bounds="[0,128][1080,2337]" drawing-order="1">
  <node text="Add" resource-id="app.pinky.inputtest:id/fab" class="android.widget.Button" package="app.pinky.inputtest" clickable="true" focusable="true" bounds="[414,1560][666,1812]" drawing-order="4" />
  <node resource-id="app.pinky.inputtest:id/list" class="android.widget.ScrollView" package="app.pinky.inputtest" focusable="true" scrollable="true" bounds="[0,254][1080,2337]" drawing-order="1">
   <node resource-id="app.pinky.inputtest:id/rows" class="android.widget.LinearLayout" package="app.pinky.inputtest" bounds="[0,254][1080,2337]" drawing-order="1">
    <node text="Row 10" class="android.widget.TextView" package="app.pinky.inputtest" clickable="true" bounds="[0,1366][1080,1534]" drawing-order="10" />
    <node text="Row 11" class="android.widget.TextView" package="app.pinky.inputtest" clickable="true" bounds="[0,1534][1080,1702]" drawing-order="11" />
    <node text="Row 12" class="android.widget.TextView" package="app.pinky.inputtest" clickable="true" bounds="[0,1702][1080,1870]" drawing-order="12" />
    <node text="Row 13" class="android.widget.TextView" package="app.pinky.inputtest" clickable="true" bounds="[0,1870][1080,2038]" drawing-order="13" />
    <node text="Row 14" class="android.widget.TextView" package="app.pinky.inputtest" clickable="true" bounds="[0,2038][1080,2206]" drawing-order="14" />
    <node text="Row 15" class="android.widget.TextView" package="app.pinky.inputtest" clickable="true" bounds="[0,2206][1080,2337]" drawing-order="15" />
   </node>
  </node>
  <node text="last: none" resource-id="app.pinky.inputtest:id/last" class="android.widget.TextView" package="app.pinky.inputtest" bounds="[0,128][1080,254]" drawing-order="2" />
  <node resource-id="app.pinky.inputtest:id/bar" class="android.widget.LinearLayout" package="app.pinky.inputtest" bounds="[0,2148][1080,2337]" drawing-order="3">
   <node text="Draft" resource-id="app.pinky.inputtest:id/draft" class="android.widget.Button" package="app.pinky.inputtest" clickable="true" focusable="true" bounds="[21,2169][367,2316]" drawing-order="1" />
   <node text="Post" resource-id="app.pinky.inputtest:id/post" class="android.widget.Button" package="app.pinky.inputtest" clickable="true" focusable="true" bounds="[367,2169][1059,2316]" drawing-order="3" />
  </node>
 </node>
</node>
</hierarchy>`

func TestConvertBarsOverLists(t *testing.T) {
	tree, err := parseUIDump([]byte(coverFixture))
	if err != nil {
		t.Fatal(err)
	}
	if fab := tree.Roots[0].Children[0].Children[0]; fab.DrawingOrder != 4 {
		t.Fatalf("drawing order %d, want 4", fab.DrawingOrder)
	}
	got := strings.Join(lines(convertTree(tree, 1080, 2400)), "\n")
	want := strings.Join([]string{
		`[0] button "Add" @540,1686`,
		`[0] list "list" @540,1295 scrollable`,
		`[0] button "Row 10" @540,1450`,
		`[0] button "Row 11" @207,1618`, // left of Add
		`[0] button "Row 12" @207,1786`,
		`[0] button "Row 13" @540,1954`,
		`[0] button "Row 14" @540,2122`, // its middle lies above the bar
		// Row 15 lies under the bar.
		`[0] text "last: none" @540,191`,
		`[0] button "Draft" @194,2242`,
		`[0] button "Post" @713,2242`,
	}, "\n")
	if got != want {
		t.Errorf("elements:\n%s\nwant:\n%s", got, want)
	}

	// A dump without drawing-order, as before Android 16, says nothing of
	// what lies on top: every row keeps its whole bounds.
	tree, _ = parseUIDump([]byte(strings.NewReplacer(` drawing-order="`, ` index="`).Replace(coverFixture)))
	got = strings.Join(lines(convertTree(tree, 1080, 2400)), "\n")
	for _, w := range []string{`"Row 11" @540,1618`, `"Row 12" @540,1786`, `"Row 15" @540,2271`} {
		if !strings.Contains(got, w) {
			t.Errorf("no %s in\n%s", w, got)
		}
	}
}

func TestRefsStayStable(t *testing.T) {
	// The same screen observed twice gets the same refs, since paths carry
	// no sibling indices.
	tree, _ := parseUIDump(fixture(settingsFixture))
	a := &screen.Screen{Elements: convertTree(tree, 1080, 2340)}
	b := &screen.Screen{Elements: convertTree(tree, 1080, 2340)}
	refs := screen.NewRefs()
	refs.Assign(a)
	refs.Assign(b)
	for i := range a.Elements {
		if a.Elements[i].Ref != b.Elements[i].Ref || a.Elements[i].Ref == 0 {
			t.Errorf("element %d: refs %d and %d", i, a.Elements[i].Ref, b.Elements[i].Ref)
		}
	}
}

// uiautomator reports the focus a web page keeps too, next to the focus of
// the app's own Pay button, which is the one that takes keys.
func TestParseUIDumpDropsAWebPagesOldFocus(t *testing.T) {
	tree, err := parseUIDump([]byte(`<hierarchy rotation="0">
<node class="android.widget.LinearLayout" package="com.example.shop" bounds="[0,0][1080,2400]">
 <node class="android.webkit.WebView" bounds="[0,820][1080,1320]">
  <node class="android.webkit.WebView" focusable="true" scrollable="true" bounds="[0,820][1080,1320]">
   <node text="Read more" class="android.widget.Button" clickable="true" focusable="true" focused="true" bounds="[21,946][341,1037]" />
  </node>
 </node>
 <node text="Pay $7.50" class="android.widget.Button" clickable="true" focusable="true" focused="true" bounds="[0,1320][1080,1580]" />
</node>
</hierarchy>`))
	if err != nil {
		t.Fatal(err)
	}
	s := &screen.Screen{Elements: convertTree(tree, 1080, 2400)}
	if f, _ := s.Focused(); f.Label != "Pay $7.50" {
		t.Errorf("focused = %q, want Pay\n%s", f.Label, strings.Join(lines(s.Elements), "\n"))
	}
}
