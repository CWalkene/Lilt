package app

import (
	"fmt"
	"math"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"lilt/internal/qqmusic"
)

type taskbarControlsTrack struct {
	id  int64
	mid string
}

const taskbarVolumeFade = 150 * time.Millisecond

// Acrylic is composited after the flyout. glass.Effect only samples RGB
// and returns opaque pixels, so clear areas of the window would turn black.
// MyGo's shader backdrop retains all four premultiplied channels.
var taskbarLens = sync.OnceValue(func() *shader.Shader {
	return shader.MustCompile(`package main

var Lift float
var Light vec2
var Rim float

func Fragment(dst vec4, pos vec2) vec4 {
	halfSize := rectSize() * 0.5
	r := halfSize.y
	q := pos - halfSize
	end := halfSize.x - r
	q.x -= clamp(q.x, -end, end)
	d := length(q)
	n := q / max(d, 0.001)
	// Bend the sampled track towards the capsule axis, most at the rim.
	u := min(1.0, d/r)
	c := backdropSample(pos - q*(0.40*Lift*u))
	// The track is already behind the lens. Add just the extra coverage
	// from magnification, or translucent tracks would darken twice.
	base := backdropSample(pos)
	if base.a < 0.999 {
		added := clamp((c.a-base.a)/(1.0-base.a), 0.0, 1.0)
		c = c * (added/max(c.a, 0.001))
	}
	edge := max(r-d, 0.0) / max(0.8, 1.0/pixelScale())
	shine := Rim * Lift * exp(-edge*edge)
	light := abs(dot(n, Light))
	return c*(1.0-shine) + vec4(light, light, light, 1.0)*shine
}
`)
})

func paintTaskbarLens(p *ui.Painter, box ui.Rect, lift, travel float32) {
	sin, cos := math.Sincos(.32 - .48*float64(travel))
	rim := float32(.38)
	if p.Preferences().HighContrast {
		rim = .85
	}
	taskbarLens().Draw(p, box, shader.Options{
		Radius: box.H / 2,
		Uniforms: map[string]any{
			"Lift": lift, "Light": [2]float32{float32(sin), float32(cos)}, "Rim": rim,
		},
	})
}

// controlsView is a small player above the taskbar cover, independent of the main window.
func (d *taskbarLyrics) controlsView() {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, d.dismissControls)
	themeDark := ui.NewMemo(func() bool {
		d.observeView()
		switch {
		case d.a.settings.TaskbarLyricsMaterial == taskbarMaterialWhite:
			return false
		case c.Vibrancy().Get():
			return c.Theme().Dark
		default:
			return d.dark
		}
	})
	background := func() s.Color {
		d.observeView()
		if d.a.settings.TaskbarLyricsMaterial != taskbarMaterialWhite && c.Vibrancy().Get() {
			// Bright content behind dark Acrylic can wash out the small clocks.
			if themeDark.Get() {
				return radixBlack(5)
			}
			return s.Transparent
		}
		return radixGray(themeDark.Get(), 2)
	}
	c.Root().Style(s.Background(s.Transparent), s.Overflow(s.Clip))

	shown := ui.NewAnimated(b2f(!d.controlsEntering), ui.Animation{Duration: taskbarControlsMotion, Ease: ui.EaseOut})
	type motionState struct {
		open, closing, ready bool
	}
	ui.Watch(func() motionState {
		d.observeView()
		return motionState{d.controlsOpen, d.controlsClosing, d.controls == nil || d.controlsBounds.Height > 0}
	}, func(st, _ motionState) {
		target := b2f(st.open && st.ready)
		motion := ui.Animation{Duration: taskbarControlsMotion, Ease: ui.EaseOut}
		if st.closing {
			motion.Ease = ui.EaseIn
		}
		shown.Animate(target, motion)
	})
	ui.Effect(func() {
		d.observeView()
		d.syncControlsMotion(shown.Get())
	})

	type controlsLayout struct {
		track taskbarControlsTrack
		open  bool
		dark  bool
	}
	ui.DynamicOn(func() controlsLayout {
		d.observeView()
		tr := d.a.pl.Current()
		if (!d.controlsOpen && !d.controlsClosing) || tr == nil {
			return controlsLayout{}
		}
		return controlsLayout{taskbarControlsTrack{tr.ID, tr.MID}, true, themeDark.Get()}
	}, func(layout controlsLayout) {
		if !layout.open {
			return
		}
		// A new track or a newly opened player starts with no held scrub.
		d.scrub = scrubState{surface: taskbarSlider}
		d.controlsBody(c, layout.dark, background, shown)
	})
}

func (d *taskbarLyrics) controlsBody(c *ui.Context, dark bool, background func() s.Color, shown *ui.Animated) {
	a, pl := d.a, d.a.pl
	p := paletteForDark(dark)
	text, muted := radixGray(dark, 12), radixGray(dark, 11)
	if dark {
		muted = text.Alpha(.86)
	}
	surface := playerSurface
	if !dark {
		surface = playerLightSurface
	}
	playing := func() bool { d.observeView(); return pl.Playing() }
	panel := ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(taskbarControlsHeight),
		s.Padding(12), s.Gap(8), s.TextColor(text), s.Background(background)).
		Disabled(func() bool { d.observeView(); return !d.controlsOpen }).
		OnHover(func(in bool) { d.setControlsHovered(c, in) })
	if d.controls == nil {
		panel.Style(s.Y(func() float32 { return float32(taskbarControlsHeight) * (1 - shown.Get()) }))
	}
	panel.Children(func() {
		ui.Row().Style(s.Height(64), s.Gap(12), s.Align(s.Center)).Children(func() {
			cover := ui.ButtonBase().Key("artwork").Style(s.Width(64), s.Height(64), s.NoShrink(true), s.Radius(7),
				s.Background(radixGray(dark, 4)), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
				Label("打开歌曲详情").OnClick(d.openSongDetails)
			cover.Children(func() {
				art := ui.NewMemo(func() *ui.Bitmap {
					d.observeView()
					a.artRevision()
					tr := pl.Current()
					if tr == nil {
						return nil
					}
					return bitmap(a.art.get(qqmusic.Sized(tr.Album.PicURL, 120), artCover))
				})
				ui.Show(func() bool { return art.Get() != nil }, func() {
					ui.Image(func() ui.ImageSource { return art.Get() }).Fit(ui.Cover).Style(s.Width(64), s.Height(64), s.Radius(7))
				}, func() {
					ui.Icon(iconNote).Style(s.Width(24), s.Height(24), s.TextColor(muted))
				})
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				title := ui.NewMemo(func() string {
					d.observeView()
					if tr := pl.Current(); tr != nil {
						return tr.Name
					}
					return ""
				})
				artist := ui.NewMemo(func() string {
					d.observeView()
					if tr := pl.Current(); tr != nil {
						return tr.ArtistNames()
					}
					return ""
				})
				ui.Spans(func() []ui.Span { return musicSpans(title.Get(), false) }).Style(s.FontSize(14), s.FontWeight(600), s.LineHeight(1.15), s.SingleLine(true)).TooltipTruncated()
				ui.Spans(func() []ui.Span { return musicSpans(artist.Get(), false) }).Style(s.FontSize(13), s.LineHeight(1.15), s.TextColor(muted), s.SingleLine(true)).TooltipTruncated()
			})
			ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				iconButton(iconPrev, 18, text, "上一首", surface).Style(s.Width(28), s.Height(28), s.NoShrink(true)).
					OnClick(func() { pl.Prev(); d.refreshView(); a.redraw() })
				playButtonFor(playing, 20, text, surface).Style(s.Width(36), s.Height(36), s.NoShrink(true)).
					OnClick(func() { pl.TogglePlay(); d.refreshView(); a.redraw() })
				iconButton(iconNext, 18, text, "下一首", surface).Style(s.Width(28), s.Height(28), s.NoShrink(true)).
					OnClick(func() { pl.Next(); d.refreshView(); a.redraw() })
			})
		})
		ui.Column().Style(s.Gap(0)).Children(func() {
			slider, position := a.scrubberWithPosition(&d.scrub, text.Alpha(.14), p.text.Alpha(0.75), 14)
			slider.Style(s.Width(s.Fill))
			ui.Row().Style(s.Height(14), s.Justify(s.SpaceBetween), s.TextColor(muted)).Children(func() {
				ui.Text(func() string { return clock(position()) }).Style(s.FontSize(11.5), s.FontFeatures("tnum"))
				ui.Text(func() string {
					d.observeView()
					return clock(pl.Duration())
				}).Style(s.FontSize(11.5), s.FontFeatures("tnum"))
				d.controlsVolumeFeedback(c, muted)
			})
		})
	})
}

func (d *taskbarLyrics) controlsVolumeFeedback(c *ui.Context, color s.Color) {
	visible := ui.NewSignal(d.volumeUntil.After(c.Now()))
	var cancel func()
	stopTimer := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	syncUntil := func(until time.Time) {
		stopTimer()
		wait := until.Sub(c.Now())
		visible.Set(wait > 0)
		if wait > 0 {
			cancel = c.After(wait, func() {
				cancel = nil
				visible.Set(d.volumeUntil.After(c.Now()))
			})
		}
	}
	if d.volumeUntil.After(c.Now()) {
		syncUntil(d.volumeUntil)
	}
	ui.Watch(func() time.Time {
		d.observeView()
		return d.volumeUntil
	}, func(until, _ time.Time) {
		syncUntil(until)
	})
	ui.OnCleanup(stopTimer)
	opacity := ui.AnimateTo(func() float32 { return b2f(visible.Get()) }, ui.Animation{Duration: taskbarVolumeFade, Ease: ui.EaseOut, NonMotion: true})
	ui.Box().Key("volume-feedback").
		Hidden(func() bool { return opacity.Get() <= 0 && !visible.Get() }).
		Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).
		PassThrough(true).Children(func() {
		ui.Text(func() string {
			d.observeView()
			d.a.viewRevision()
			return fmt.Sprintf("音量：%.0f%%", d.a.volume*100)
		}).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(color), ui.LiveOpacity(opacity))
	})
}
