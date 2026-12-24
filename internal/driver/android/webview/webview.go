// Package webview knows the web views in an Android app's tree, and which
// focus in it is out of date: a page keeps the focus of its own element
// when the focus moves on to one of the app's views, so the tree shows two.
package webview

import "strings"

// IsClass reports whether a class is a web view: Android's, Chromium's, or
// a super-app's own engine (Tencent's X5 and XWeb, UC's U4 in Alipay).
func IsClass(cls string) bool {
	if strings.Contains(cls[strings.LastIndexByte(cls, '.')+1:], "WebView") {
		return true
	}
	for _, p := range []string{"org.chromium.", "com.uc.webview.", "com.uc.webkit.", "com.tencent.smtt.", "com.tencent.xweb."} {
		if strings.HasPrefix(cls, p) {
			return true
		}
	}
	return false
}

// DropOldFocus clears the focus of what is in the web views of a window
// when a view of the app outside them has it: Android gives keys to that
// view, and a window has only one. A focused view around a web view says
// nothing against the page's focus. look returns a node's class, its
// focused flag and its children.
func DropOldFocus[N any](root *N, look func(*N) (class string, focused *bool, children []*N)) {
	var old []*bool
	moved := false
	// walk reports whether n or something in it is focused.
	var walk func(n *N, web bool) bool
	walk = func(n *N, web bool) bool {
		class, focused, children := look(n)
		web = web || IsClass(class)
		inside := false
		for _, c := range children {
			inside = walk(c, web) || inside
		}
		if *focused && web {
			old = append(old, focused)
		} else if *focused && !inside {
			moved = true
		}
		return *focused || inside
	}
	walk(root, false)
	if moved {
		for _, f := range old {
			*f = false
		}
	}
}
