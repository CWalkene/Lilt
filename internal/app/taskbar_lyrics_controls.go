package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	taskbarControlsWidth   = 360
	taskbarControlsHeight  = 124
	taskbarControlsHover   = 250 * time.Millisecond
	taskbarControlsMotion  = 180 * time.Millisecond
	taskbarMaterialWhite   = "white"
	taskbarMaterialAcrylic = "acrylic"
)

func (s settings) taskbarControlsVibrancy() mygo.Vibrancy {
	if s.TaskbarLyricsMaterial == taskbarMaterialWhite {
		return mygo.VibrancyNone
	}
	return mygo.VibrancyAcrylic
}

func (a *app) setTaskbarLyricsMaterial(material string) {
	a.settings.TaskbarLyricsMaterial = material
	a.settings.save()
	if d := a.taskbarLyrics; d != nil && d.controls != nil && !d.controls.IsDestroyed() {
		d.controls.SetVibrancy(a.settings.taskbarControlsVibrancy())
	}
	a.redraw()
}

func (a *app) setTaskbarLyricsCover(show bool) {
	a.settings.TaskbarLyricsHideCover = !show
	a.settings.save()
	if d := a.taskbarLyrics; d != nil {
		if !show {
			d.destroyCoverWindow()
		} else {
			d.syncCoverWindow()
		}
	}
	a.redraw()
}

// Only the cover owns an interactive taskbar rectangle; the lyric host stays
// transparent to input, including clicks sent to Explorer's other threads.
func (d *taskbarLyrics) syncCoverWindow() {
	if d.a.win == nil {
		return
	}
	tr := d.a.pl.Current()
	if !d.visible || !d.a.settings.TaskbarLyrics || !d.a.settings.showTaskbarLyricsCover() || d.win == nil || d.win.IsDestroyed() || tr == nil || tr.Album.PicURL == "" {
		d.destroyCoverWindow()
		return
	}
	if d.coverWin == nil || d.coverWin.IsDestroyed() {
		p := taskbarLyricsCoverPlacement(d.placement)
		if p.width <= 0 || p.height <= 0 {
			return
		}
		dpi := max(p.dpi, 96)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: "任务栏歌曲封面", Panel: true, Hidden: true, Frameless: true,
			Transparent: true, DisableShadow: true, DisableResize: true,
			Width: max(1, p.width*96/int(dpi)), Height: max(1, p.height*96/int(dpi)),
			Content: ui.View(d.coverView),
		})
		d.coverWin, d.coverReady = w, false
		w.SetIgnoreMouseEvents(false)
		styleDesktopLyricsWindow(w)
		if err := guardTaskbarLyricsCoverInput(d); err != nil {
			d.reportError(err)
			d.destroyCoverWindow()
			return
		}
		if err := placeTaskbarLyricsCover(w, d.placement); err != nil {
			d.reportError(err)
			d.destroyCoverWindow()
			return
		}
		w.OnReadyToShow(func() {
			if d.coverWin == w {
				d.coverReady = true
				d.syncCoverWindow()
			}
		})
		w.OnClosed(func() {
			if d.coverWin == w {
				d.coverWin, d.coverReady = nil, false
				d.closeControls()
			}
		})
		d.refreshView()
		return
	}
	if err := placeTaskbarLyricsCover(d.coverWin, d.placement); err != nil {
		d.reportError(err)
		d.destroyCoverWindow()
		return
	}
	if d.coverReady && !d.coverWin.IsVisible() {
		d.coverWin.Invalidate()
		d.coverWin.ShowInactive()
	}
}

func (d *taskbarLyrics) destroyCoverWindow() {
	d.coverHovered = false
	d.coverEntered = time.Time{}
	d.coverFocusSet = false
	d.closeControls()
	w := d.coverWin
	d.coverWin, d.coverReady = nil, false
	if w != nil && !w.IsDestroyed() {
		detachTaskbarLyricsWindow(w)
		w.Destroy()
	}
}

func (d *taskbarLyrics) cancelHoverTimers() {
	if d.hoverOpenCancel != nil {
		d.hoverOpenCancel()
		d.hoverOpenCancel = nil
	}
	if d.hoverCloseCancel != nil {
		d.hoverCloseCancel()
		d.hoverCloseCancel = nil
	}
}

func (d *taskbarLyrics) setCoverHovered(c *ui.Context, hovered bool) {
	entered := hovered && !d.coverHovered
	d.coverHovered = hovered
	if entered && !d.controlsOpen {
		d.coverEntered = c.Now()
		if d.hoverOpenCancel != nil {
			d.hoverOpenCancel()
		}
		d.hoverOpenCancel = c.After(taskbarControlsHover, func() {
			d.hoverOpenCancel = nil
			if !d.coverHovered || d.controlsOpen {
				return
			}
			d.coverEntered = time.Time{}
			if w := d.coverWin; w != nil {
				w.Update(func() {
					if d.coverWin == w && d.coverHovered && !d.controlsOpen {
						d.openControls()
					}
				})
			} else {
				d.openControls()
			}
		})
	} else if !hovered || d.controlsOpen {
		d.coverEntered = time.Time{}
		if d.hoverOpenCancel != nil {
			d.hoverOpenCancel()
			d.hoverOpenCancel = nil
		}
	}
	d.syncControlsHoverClose(c)
}

func (d *taskbarLyrics) setControlsHovered(c *ui.Context, hovered bool) {
	d.controlsHovered = hovered
	d.syncControlsHoverClose(c)
}

func (d *taskbarLyrics) syncControlsHoverClose(c *ui.Context) {
	if !d.controlsOpen {
		d.controlsLeft = time.Time{}
		if d.hoverCloseCancel != nil {
			d.hoverCloseCancel()
			d.hoverCloseCancel = nil
		}
		return
	}
	if d.coverHovered || d.controlsHovered || d.scrub.held {
		d.controlsLeft = time.Time{}
		if d.hoverCloseCancel != nil {
			d.hoverCloseCancel()
			d.hoverCloseCancel = nil
		}
		return
	}
	if d.hoverCloseCancel != nil {
		return
	}
	left := c.Now()
	d.controlsLeft = left
	// 留出跨越封面与面板间隙的时间，拖动进度条时保持展开。
	d.hoverCloseCancel = c.After(300*time.Millisecond, func() {
		d.hoverCloseCancel = nil
		if !d.controlsOpen || d.coverHovered || d.controlsHovered || d.scrub.held {
			return
		}
		if w := d.controls; w != nil {
			w.Update(func() {
				if d.controls == w && d.controlsLeft == left && !d.coverHovered && !d.controlsHovered && !d.scrub.held {
					d.dismissControls()
				}
			})
		} else {
			d.dismissControls()
		}
	})
}

func (d *taskbarLyrics) openControls() {
	if d.controlsOpen {
		return
	}
	tr := d.a.pl.Current()
	if !d.visible || !d.a.settings.TaskbarLyrics || !d.a.settings.showTaskbarLyricsCover() || tr == nil || tr.Album.PicURL == "" || d.a.quitting {
		return
	}
	d.controlsOpen = true
	if d.controlsClosing {
		d.controlsClosing = false
		d.refreshView()
		d.a.redraw()
		return
	}
	d.controlsEntering = true
	if d.controls != nil {
		d.showControls()
		d.refreshView()
		d.a.redraw()
		return
	}
	// The same actions work in Tester without creating native windows.
	if d.coverWin == nil {
		d.refreshView()
		d.a.redraw()
		return
	}
	bounds := d.coverWin.Bounds()
	placement := mygo.PlacementTopStart
	if d.placement.rightAligned {
		placement = mygo.PlacementTopEnd
	}
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Parent: d.coverWin, Anchor: mygo.Rectangle{Width: bounds.Width, Height: bounds.Height},
		Placement: placement, Gap: 16, Width: taskbarControlsWidth, Height: taskbarControlsHeight,
		Shadow: true, Hidden: true, Vibrancy: mygo.VibrancyAcrylic, Content: ui.View(d.controlsView),
	})
	// Windows can enable a backdrop later only when the window was created
	// with material support. Disable it before showing the opaque white panel.
	w.SetVibrancy(d.a.settings.taskbarControlsVibrancy())
	d.controls = w
	w.OnClosed(func() {
		if d.controls == w {
			d.controls, d.controlsOpen, d.scrub = nil, false, scrubState{}
			d.controlsHovered, d.controlsLeft = false, time.Time{}
			d.controlsEntering, d.controlsClosing = false, false
			d.controlsReady = false
			d.controlsBounds, d.controlsFrame = mygo.Rectangle{}, mygo.Rectangle{}
			d.a.redraw()
		}
	})
	w.OnReadyToShow(func() {
		if d.controls == w {
			d.controlsReady = true
			if d.controlsOpen && d.visible && !d.a.quitting {
				styleTaskbarControls(w)
			}
			d.showControls()
		}
	})
	d.a.redraw()
}

func (d *taskbarLyrics) showControls() {
	w := d.controls
	if w == nil || !d.controlsReady || !d.controlsOpen || !d.visible || d.a.quitting || d.coverWin == nil {
		return
	}
	bounds := d.coverWin.Bounds()
	w.SetAnchor(mygo.Rectangle{Width: bounds.Width, Height: bounds.Height})
	w.SetSize(taskbarControlsWidth, taskbarControlsHeight)
	d.controlsBounds = w.Bounds()
	d.controlsFrame = taskbarControlsFrame(d.controlsBounds, 0)
	w.SetBounds(d.controlsFrame)
	w.ShowInactive()
	d.refreshView()
	w.Invalidate()
}

func (d *taskbarLyrics) closeControls() {
	d.cancelHoverTimers()
	open := d.controlsOpen || d.controlsClosing
	w := d.controls
	d.controls, d.controlsOpen, d.scrub = nil, false, scrubState{}
	d.volumeUntil = time.Time{}
	d.controlsHovered, d.controlsLeft = false, time.Time{}
	d.controlsEntering, d.controlsClosing = false, false
	d.controlsReady = false
	d.controlsBounds, d.controlsFrame = mygo.Rectangle{}, mygo.Rectangle{}
	if w != nil && !w.IsDestroyed() {
		w.Destroy()
	}
	if open {
		d.refreshView()
		d.a.redraw()
	}
}

func (d *taskbarLyrics) hideControls() {
	d.cancelHoverTimers()
	d.controlsOpen, d.controlsClosing, d.controlsEntering = false, false, false
	d.controlsHovered, d.controlsLeft, d.scrub = false, time.Time{}, scrubState{}
	// 面板保留到歌词窗口关闭，避免与播放中的歌词帧交错释放合成表面。
	if w := d.controls; w != nil {
		w.Hide()
	}
	if d.visible && d.ready {
		d.present()
	}
	d.refreshView()
	d.a.redraw()
}

func (d *taskbarLyrics) dismissControls() {
	if !d.controlsOpen {
		return
	}
	if d.hoverCloseCancel != nil {
		d.hoverCloseCancel()
		d.hoverCloseCancel = nil
	}
	d.controlsOpen, d.controlsClosing, d.scrub = false, true, scrubState{}
	d.controlsHovered, d.controlsLeft = false, time.Time{}
	d.refreshView()
	d.a.redraw()
}

func taskbarControlsFrame(bounds mygo.Rectangle, shown float32) mygo.Rectangle {
	height := max(1, int(float32(bounds.Height)*shown+0.5))
	bounds.Y += bounds.Height - height
	bounds.Height = height
	return bounds
}

func (d *taskbarLyrics) syncControlsMotion(shown float32) {
	if shown == 1 {
		d.controlsEntering = false
	}
	if w := d.controls; w != nil {
		if d.controlsBounds.Height == 0 {
			if d.controlsClosing {
				w.Update(func() {
					if d.controls == w && d.controlsClosing && !d.controlsOpen {
						d.hideControls()
					}
				})
			}
			return
		}
		frame := taskbarControlsFrame(d.controlsBounds, shown)
		if frame != d.controlsFrame || shown == 0 && d.controlsClosing {
			d.controlsFrame = frame
			// 在构建完成后调整原生窗口，让亚克力背景与内容一同展开或收起。
			w.Update(func() {
				if d.controls != w || d.controlsFrame != frame {
					return
				}
				if shown == 0 && d.controlsClosing && !d.controlsOpen {
					d.hideControls()
				} else {
					w.SetBounds(frame)
				}
			})
		}
	} else if shown == 0 && d.controlsClosing {
		d.hideControls()
	}
}

func (d *taskbarLyrics) openSongDetails() {
	if d.a.pl.Current() == nil || d.a.quitting {
		return
	}
	d.dismissControls()
	d.a.nowPlaying = true
	d.a.showMain()
	d.a.redraw()
}

func (d *taskbarLyrics) toggleMainWindow() {
	focused := d.coverMainFocused
	captured := d.coverFocusSet
	d.coverFocusSet = false
	if d.a.quitting {
		return
	}
	d.dismissControls()
	if w := d.a.win; w != nil {
		if !captured {
			focused = w.IsFocused()
		}
		if focused {
			w.Minimize()
			return
		}
	}
	d.a.showMain()
}
