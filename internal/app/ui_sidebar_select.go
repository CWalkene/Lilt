package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sidebarPick identifies the highlighted row and its scroll viewport, if any.
type sidebarPick struct {
	row  ui.Element
	clip ui.Element
}

type sidebarSelection struct {
	current *ui.Signal[sidebarPick]
}

// sidebarPickTarget points a sidebar row's selection binding at the highlight,
// clipped to its scroll viewport.
type sidebarPickTarget struct {
	sel  *sidebarSelection
	clip ui.Element
}

func (a *app) sidebarSelection() *sidebarSelection {
	if a.sidebarSel == nil {
		a.sidebarSel = &sidebarSelection{current: ui.NewSignal(sidebarPick{})}
	}
	return a.sidebarSel
}

func (s *sidebarSelection) within(clip ui.Element) sidebarPickTarget {
	return sidebarPickTarget{sel: s, clip: clip}
}

// unclipped targets a sidebar row outside the scrolling playlist list.
func (s *sidebarSelection) unclipped() sidebarPickTarget {
	return sidebarPickTarget{sel: s}
}

// bind points the highlight at row while selected reports true.
func (t sidebarPickTarget) bind(row ui.Element, selected func() bool) {
	s := t.sel
	clearPick := func() {
		if s.current.Peek().row == row {
			s.current.Set(sidebarPick{})
		}
	}
	ui.Watch(selected, func(on, _ bool) {
		if on {
			s.current.Set(sidebarPick{row: row, clip: t.clip})
		} else {
			clearPick()
		}
	})
	ui.OnCleanup(clearPick)
}

// paint draws the selection highlight in container's coordinates, before its
// children so item text and icons stay above it.
func (s *sidebarSelection) paint(p *ui.Painter, r ui.Rect, container ui.Element, fill s.Color, radius float32) {
	target := s.current.Peek()
	if !target.row.Valid() {
		return
	}
	rect := target.row.LayoutBounds()
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	bounds := container.LayoutBounds()
	clip, ok := sidebarPillClip(r, bounds, target.clip)
	if !ok {
		return
	}
	rect.X += r.X - bounds.X
	rect.Y += r.Y - bounds.Y
	p.Clip(clip, 0, func() { p.Fill(rect, fill, radius) })
}

// sidebarPillClip clips the pill to the sidebar item viewport inside r.
func sidebarPillClip(r, bounds ui.Rect, clipEl ui.Element) (ui.Rect, bool) {
	clip := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	if clipEl.Valid() {
		cb := clipEl.LayoutBounds()
		if cb.W <= 0 || cb.H <= 0 {
			return clip, false
		}
		x := max(clip.X, r.X+cb.X-bounds.X)
		y := max(clip.Y, r.Y+cb.Y-bounds.Y)
		right := min(clip.X+clip.W, r.X+cb.X-bounds.X+cb.W)
		bottom := min(clip.Y+clip.H, r.Y+cb.Y-bounds.Y+cb.H)
		clip = ui.Rect{X: x, Y: y, W: right - x, H: bottom - y}
	}
	return clip, clip.W > 0 && clip.H > 0
}
