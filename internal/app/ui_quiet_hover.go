package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const scrollHoverQuiet = 100 * time.Millisecond
const listHoverGlideDuration = 175 * time.Millisecond
const rowHoverRevealDelay = 0
const rowHoverFadeDuration = time.Nanosecond

func rowHoverReveal(row ui.Element, hovered func() bool) func() bool {
	return func() bool { return row.FocusVisible() || hovered() }
}

// scrollHoverAllowed keeps stationary pointers from lighting up passing rows.
func scrollHoverAllowed(container ui.Element, scrollY func() float32) func() bool {
	c := ui.Current()
	allowed := ui.NewSignal(true)
	var last, frozen ui.Point
	var cancel func()
	ui.Watch(scrollY, func(y, previous float32) {
		if math.Abs(float64(y-previous)) <= 0.5 {
			return
		}
		frozen = last
		allowed.Set(false)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(scrollHoverQuiet, func() { allowed.Set(true) })
	})
	container.OnPointerMove(func(x, y float32) {
		last = ui.Point{X: x, Y: y}
		dx, dy := x-frozen.X, y-frozen.Y
		if dx*dx+dy*dy > 6.25 {
			if cancel != nil {
				cancel()
				cancel = nil
			}
			allowed.Set(true)
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return allowed.Get
}

func quietHoverTint(p palette) s.Color {
	if p.hover.A > 0 && p.hover.A < 255 {
		return p.hover.Alpha(0.65)
	}
	return p.hover.Alpha(0.52)
}

type hoverGlideTarget struct{}

// within keeps API compatibility with upstream list and sidebar callers.
func (t hoverGlideTarget) within(ui.Element) *hoverGlideTarget {
	return &t
}

func (t *hoverGlideTarget) bind(row ui.Element, _, allowHover func() bool) func() bool {
	inside := ui.NewSignal(false)
	row.OnHover(inside.Set)
	return func() bool { return inside.Get() && allowHover() }
}

// currentRowFill is the playing row's background at rest (0), under the pointer (1) and pressed (2).
func currentRowFill(p palette, level int) s.Color {
	if p.glass {
		return white.Alpha([...]float32{0.12, 0.16, 0.2}[level])
	}
	return radixGreen(p.dark, 3+level)
}

// background applies instant hover, focus, pressed and playing fills without a gliding capsule.
func (t *hoverGlideTarget) background(row ui.Element, p palette, playing, allowHover func() bool) func() bool {
	hovered := t.bind(row, playing, allowHover)
	pressed := ui.NewSignal(false)
	row.OnPress(pressed.Set)
	row.Style(s.Background(func() s.Color {
		on, isPressed := playing(), pressed.Get()
		active := hovered() || row.FocusVisible() || isPressed
		switch {
		case on && isPressed:
			return currentRowFill(p, 2)
		case on && active:
			return currentRowFill(p, 1)
		case on:
			return currentRowFill(p, 0)
		case isPressed && p.press.A > 0:
			return p.press
		case active:
			return p.hover
		default:
			return s.Transparent
		}
	}))
	return hovered
}

func hoverGlide(ui.Element, s.Color, float32, time.Duration, float32, float32) *hoverGlideTarget {
	return &hoverGlideTarget{}
}

type menuHoverRow struct {
	row    ui.Element
	active bool
}

func menuHoverGlide(container ui.Element, fill s.Color, radius float32) *ui.Signal[menuHoverRow] {
	current := ui.NewSignal(menuHoverRow{})
	ui.Effect(func() {
		current.Get()
		container.Repaint()
	})
	container.Draw(func(p *ui.Painter, r ui.Rect) {
		target := current.Peek()
		if !target.active || !target.row.Valid() {
			return
		}
		bounds, row := container.LayoutBounds(), target.row.LayoutBounds()
		if row.W <= 0 || row.H <= 0 {
			return
		}
		pill := ui.Rect{
			X: r.X + row.X - bounds.X,
			Y: r.Y + row.Y - bounds.Y,
			W: row.W,
			H: row.H,
		}
		p.Clip(r, 0, func() {
			p.Fill(pill, fill, radius)
		})
	})
	return current
}
