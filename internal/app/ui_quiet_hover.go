package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const scrollHoverQuiet = 100 * time.Millisecond

func rowHoverReveal(row ui.Element, hovered bool) bool {
	return hovered || row.FocusVisible()
}

type scrollHoverState struct {
	lastY        float32
	hasY         bool
	quietUntil   time.Time
	frozen       bool
	freezeX      float32
	freezeY      float32
	hasFreezePos bool
}

// scrollHoverAllowed keeps stationary pointers from lighting up passing rows.
// Call it after TrackScroll and before building the rows.
func scrollHoverAllowed(c *ui.Context, container ui.Element, scrollY float32) bool {
	st := ui.Local(container, "scroll-quiet", func() scrollHoverState { return scrollHoverState{} })
	dy := scrollY - st.lastY
	moving := st.hasY && (dy > 0.5 || dy < -0.5)
	st.lastY, st.hasY = scrollY, true
	if !moving && !st.frozen {
		return true
	}

	now := c.Now()
	if !moving && !now.Before(st.quietUntil) {
		st.frozen = false
		return true
	}
	x, y, over := container.PointerPosition()
	if moving {
		st.frozen = true
		st.freezeX, st.freezeY, st.hasFreezePos = x, y, over
		st.quietUntil = now.Add(scrollHoverQuiet)
	} else if over {
		dx, dy := x-st.freezeX, y-st.freezeY
		if !st.hasFreezePos || dx*dx+dy*dy > 2.5*2.5 {
			st.frozen = false
			return true
		}
	}
	if over {
		c.After(st.quietUntil.Sub(now))
	}
	return false
}

func quietRowBackground(row ui.Element, p palette, playing, hovered bool) ui.Color {
	pressed := row.Pressed()
	active := hovered || row.FocusVisible() || pressed
	switch {
	case playing && pressed:
		return radixGreen(p.dark, 5)
	case playing && active:
		return radixGreen(p.dark, 4)
	case playing:
		return radixGreen(p.dark, 3)
	case pressed && p.press.A > 0:
		return p.press
	case active:
		return p.hover
	default:
		return ui.Transparent
	}
}
