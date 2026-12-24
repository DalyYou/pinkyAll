package webview

import (
	"slices"
	"testing"
)

type node struct {
	class   string
	focused bool
	kids    []*node
}

func focusedIn(n *node) []string {
	var out []string
	if n.focused {
		out = append(out, n.class)
	}
	for _, k := range n.kids {
		out = append(out, focusedIn(k)...)
	}
	return out
}

func TestDropOldFocus(t *testing.T) {
	view := func(class string, focused bool, kids ...*node) *node { return &node{class, focused, kids} }
	const web = "android.webkit.WebView"
	for _, tt := range []struct {
		name string
		root *node
		want []string
	}{
		{"the app's button after the page", view("Root", false, view(web, false, view("Link", true)), view("Pay", true)), []string{"Pay"}},
		{"the app's button before the page", view("Root", false, view("Pay", true), view(web, false, view("Link", true))), []string{"Pay"}},
		{"the page itself", view("Root", false, view(web, false, view(web, true)), view("Pay", true)), []string{"Pay"}},
		{"two pages", view("Root", false, view(web, false, view("Link", true)), view(web, false, view("Field", true)), view("Pay", true)), []string{"Pay"}},
		{"another engine", view("Root", false, view("com.tencent.smtt.webkit.X", false, view("Link", true)), view("Pay", true)), []string{"Pay"}},
		{"only the page", view("Root", false, view(web, false, view("Link", true)), view("Pay", false)), []string{"Link"}},
		{"a focused view around the page", view("Root", false, view("Holder", true, view(web, false, view("Link", true)))), []string{"Holder", "Link"}},
		{"no page", view("List", true, view("Row", true)), []string{"List", "Row"}},
	} {
		DropOldFocus(tt.root, func(n *node) (string, *bool, []*node) { return n.class, &n.focused, n.kids })
		if got := focusedIn(tt.root); !slices.Equal(got, tt.want) {
			t.Errorf("%s: focused = %q, want %q", tt.name, got, tt.want)
		}
	}
}
