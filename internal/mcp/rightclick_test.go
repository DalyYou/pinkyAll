package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/screen"
)

type mcpRightClickDev struct {
	*demo.Device
	clicks *[]string
}

func (d *mcpRightClickDev) MouseClick(_ context.Context, button driver.MouseButton, p screen.Point) error {
	*d.clicks = append(*d.clicks, fmt.Sprintf("%s %d,%d", button, p.X, p.Y))
	return nil
}

type mcpRightClickProvider struct {
	dev  *mcpRightClickDev
	info driver.Info
}

func (p mcpRightClickProvider) Platform() driver.Platform { return p.info.Platform }
func (p mcpRightClickProvider) List(context.Context) ([]driver.Info, error) {
	return []driver.Info{p.info}, nil
}
func (p mcpRightClickProvider) Open(context.Context, string) (driver.Device, error) { return p.dev, nil }

// TestPhoneTapRightClick: phone_tap and phone_batch offer button:right for
// desktop devices, and forward it to the gateway's MouseClicker rather than a
// left tap or an unsupported long press.
func TestPhoneTapRightClick(t *testing.T) {
	var clicks []string
	base := demo.NewDevice("win", "DESKTOP-8TPN5UM", driver.Windows)
	dev := &mcpRightClickDev{Device: base, clicks: &clicks}
	h := newHarness(t, func(o *gateway.Options) {
		o.Providers = []driver.Provider{mcpRightClickProvider{dev: dev, info: dev.Info()}}
	})
	c := h.connect(t, "claude-code")
	tools, err := c.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "phone_tap" && tool.Name != "phone_batch" {
			continue
		}
		schema, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(schema), `"button"`) || !strings.Contains(string(schema), `"right"`) {
			t.Fatalf("%s schema misses button:right: %s", tool.Name, schema)
		}
	}
	text, _ := c.call(t, "phone_connect", map[string]any{"task": "Open the context menu"})
	refOf(t, text, "Calculator")

	if text, isErr := c.call(t, "phone_tap", map[string]any{"x": 328, "y": 228, "button": "middle"}); !isErr {
		t.Fatalf("middle button was accepted: %s", text)
	}
	if text, isErr := c.call(t, "phone_tap", map[string]any{"x": 328, "y": 228, "button": "right", "long_press": true}); !isErr {
		t.Fatalf("right button with long_press was accepted: %s", text)
	}

	text, isErr := c.call(t, "phone_tap", map[string]any{"x": 328, "y": 228, "button": "right"})
	if isErr || !strings.HasPrefix(text, "settled") {
		t.Fatalf("right click: %s", text)
	}
	if len(clicks) != 1 || clicks[0] != "right 328,228" {
		t.Fatalf("clicks = %v, want one right click at 328,228", clicks)
	}

	text, isErr = c.call(t, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "tap", "x": 100, "y": 200, "button": "right"},
	}})
	if isErr || !strings.HasPrefix(text, "settled") {
		t.Fatalf("batch right click: %s", text)
	}
	if len(clicks) != 2 || clicks[1] != "right 100,200" {
		t.Fatalf("clicks = %v, want a second right click at 100,200", clicks)
	}
	if len(base.Inputs()) != 0 {
		t.Fatalf("a left tap was also sent: %v", base.Inputs())
	}
}
