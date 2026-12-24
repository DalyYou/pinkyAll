package gateway

import (
	"context"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// MouseClick injects a desktop mouse button click on the mirror, e.g.
// right-click to open a context menu. The person's input pauses the agent.
func (g *Gateway) MouseClick(deviceID string, button driver.MouseButton, p screen.Point) error {
	_, dev, err := g.personInput(deviceID)
	if err != nil {
		return err
	}
	c, ok := dev.(driver.MouseClicker)
	if !ok {
		return driver.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(g.ctx, 10*time.Second)
	defer cancel()
	return c.MouseClick(ctx, button, p)
}

// MouseScroll injects a wheel gesture on the mirror of a desktop device, e.g.
// scrolling a remote Windows PC with the mouse wheel. The person's input pauses
// the agent.
func (g *Gateway) MouseScroll(deviceID string, p screen.Point, dx, dy int) error {
	_, dev, err := g.personInput(deviceID)
	if err != nil {
		return err
	}
	c, ok := dev.(driver.MouseScroller)
	if !ok {
		return driver.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(g.ctx, 10*time.Second)
	defer cancel()
	return c.MouseScroll(ctx, p, dx, dy)
}
