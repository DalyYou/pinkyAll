package ui

import "github.com/ebitengine/purego"

// panelFloats reports whether the desktop keeps the floating panel over the
// other windows: X11 does, and so does Wayland where MyGo can make the panel
// a layer surface, which takes gtk-layer-shell and a compositor that speaks
// wlr-layer-shell. Elsewhere, as on GNOME, the panel is a window like any
// other. Call it on the main thread once GTK runs.
func panelFloats() bool {
	var x11Type, display func() uintptr
	var isA func(instance, gtype uintptr) bool
	// GTK may be built without X11.
	if bindC("libgdk-3.so.0", "gdk_x11_display_get_type", &x11Type) && bindC("libgdk-3.so.0", "gdk_display_get_default", &display) &&
		bindC("libgobject-2.0.so.0", "g_type_check_instance_is_a", &isA) && isA(display(), x11Type()) {
		return true
	}
	var layers func() bool // gtk-layer-shell 0.5; MyGo needs it too
	return bindC("libgtk-layer-shell.so.0", "gtk_layer_is_supported", &layers) && layers()
}

// bindC sets fn to a function of a C library, and reports whether the
// library has it.
func bindC(lib, name string, fn any) bool {
	h, err := purego.Dlopen(lib, purego.RTLD_NOW)
	if err != nil {
		return false
	}
	sym, err := purego.Dlsym(h, name)
	if err != nil {
		return false
	}
	purego.RegisterFunc(fn, sym)
	return true
}
