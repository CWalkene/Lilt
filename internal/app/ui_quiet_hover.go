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
const glidePosEpsilon = 0.05
const glideVelEpsilon = 2.0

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

type hoverGlideAxis struct {
	pos, vel float64
}

func (a *hoverGlideAxis) set(v float32) {
	a.pos = float64(v)
	a.vel = 0
}

// step advances a critically damped spring analytically toward target, keeping
// velocity across retargets so sweeping between rows never stalls or resets.
func (a *hoverGlideAxis) step(target float32, omega, dt float64) bool {
	t := float64(target)
	d0 := a.pos - t
	if math.Abs(d0) <= glidePosEpsilon && math.Abs(a.vel) <= glideVelEpsilon {
		a.pos = t
		a.vel = 0
		return false
	}
	if dt > 0 {
		e := math.Exp(-omega * dt)
		c2 := a.vel + omega*d0
		d := (d0 + c2*dt) * e
		v := (a.vel - omega*c2*dt) * e
		if math.Abs(d) <= glidePosEpsilon && math.Abs(v) <= glideVelEpsilon {
			a.pos = t
			a.vel = 0
			return false
		}
		a.pos = t + d
		a.vel = v
	}
	return true
}

func hoverGlide(ui.Element, s.Color, float32, time.Duration, float32, float32) *hoverGlideTarget {
	return &hoverGlideTarget{}
}

// hoverGlideWith keeps hover instant while painting behind (e.g. sidebar selection) in container.
func hoverGlideWith(container ui.Element, _ s.Color, _ float32, _ time.Duration, _, _ float32, behind func(p *ui.Painter, r ui.Rect)) *hoverGlideTarget {
	if behind != nil {
		container.Draw(behind)
	}
	return &hoverGlideTarget{}
}

type menuHoverRow struct {
	row    ui.Element
	active bool
}

func menuHoverGlide(container ui.Element, fill s.Color, radius float32) *ui.Signal[menuHoverRow] {
	c := ui.Current()
	current := ui.NewSignal(menuHoverRow{})
	var x, y, w, h hoverGlideAxis
	var lastPaint time.Time
	var shown, moving bool
	omega := 6.64 / listHoverGlideDuration.Seconds()
	ui.Effect(func() {
		current.Get()
		container.Repaint()
	})
	container.Draw(func(p *ui.Painter, r ui.Rect) {
		target := current.Peek()
		if !target.row.Valid() {
			shown, moving = false, false
			return
		}
		bounds, row := container.LayoutBounds(), target.row.LayoutBounds()
		if row.W <= 0 || row.H <= 0 {
			return
		}
		tx, ty := row.X-bounds.X, row.Y-bounds.Y
		now := p.Now()
		if !shown || c.Preferences().ReduceMotion {
			x.set(tx)
			y.set(ty)
			w.set(row.W)
			h.set(row.H)
			shown, moving = true, false
		} else {
			dt := 0.0
			if moving {
				dt = min(0.05, max(0, now.Sub(lastPaint).Seconds()))
			}
			mx, my := x.step(tx, omega, dt), y.step(ty, omega, dt)
			mw, mh := w.step(row.W, omega, dt), h.step(row.H, omega, dt)
			moving = mx || my || mw || mh
		}
		lastPaint = now
		if moving {
			p.RepaintNext()
		}
		if target.active {
			p.Clip(r, 0, func() {
				pill := ui.Rect{X: r.X + tx, Y: r.Y + ty, W: float32(w.pos), H: float32(h.pos)}
				p.Transform(ui.Matrix{A: 1, D: 1, X: float32(x.pos) - tx, Y: float32(y.pos) - ty}, func() {
					p.Fill(pill, fill, radius)
				})
			})
		}
	})
	return current
}
