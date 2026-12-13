package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Scrolling Home under a stationary pointer hides the playlist play button until scrolling settles.
func TestQuietHoverHomePlaylistCard(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	for i := range 40 {
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(i + 1), Name: fmt.Sprintf("Playlist %02d", i)})
	}
	a.open(route{page: pageHome})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	name := a.featured[0].Name
	card := find(t, tt, name)
	pointer := ui.Point{X: card.Center().X, Y: card.Y + card.W/2}
	tt.MoveTo(pointer)
	play := func() bool { _, ok := tt.Find("播放"); return ok }
	if !play() {
		t.Fatal("hovering the playlist did not reveal its play button")
	}
	tt.Scroll(pointer, 0, 32)
	if moved := find(t, tt, name); moved.Y >= card.Y || !moved.Contains(pointer) {
		t.Fatalf("scrolling moved the card from %v to %v, pointer at %v", card, moved, pointer)
	}
	if play() {
		t.Fatal("the play button stayed visible during the scroll quiet window")
	}
	tt.Advance(scrollHoverQuiet + 20*time.Millisecond)
	if !play() {
		t.Fatal("the play button did not return under the stationary pointer")
	}
}

// The song list switches hover immediately with no ghosting and suppresses hover and heart while the wheel moves.
func TestQuietHoverTrackList(t *testing.T) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 32)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Track %d", i)}
	}
	state := &listScrollState{}
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.trackRowsWithState(state, tracks, false, func() {})
	}, 800, 420)
	r, ok := tt.Find(tracks[2].Name)
	if !ok {
		t.Fatal("test track is missing")
	}
	x, y := r.X+20, r.Y+r.H/2
	heart := func() bool { _, ok := tt.Find("喜欢"); return ok }
	other, ok := tt.Find(tracks[1].Name)
	if !ok {
		t.Fatal("adjacent test track is missing")
	}
	rest := tt.Image()
	if _, ok := tt.Find("3"); !ok {
		t.Fatal("test track did not show its rank at rest")
	}
	tt.MoveTo(ui.Point{X: other.X + 20, Y: other.Y + other.H/2})
	tt.Advance(10 * time.Millisecond)
	assertHoverShown(t, tt, rest, other)
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Advance(10 * time.Millisecond)
	assertHoverHidden(t, tt, rest, other)
	assertHoverShown(t, tt, rest, r)
	if !heart() {
		t.Fatal("hover did not reveal the heart")
	}
	if _, ok := tt.Find("3"); ok {
		t.Fatal("hover did not replace the track rank with its play affordance")
	}
	tt.Wheel(ui.Point{X: x, Y: y}, 0, 180, false, 0)
	tt.Advance(20 * time.Millisecond)
	if state.scroll.Y() == 0 {
		t.Fatal("wheel did not scroll the list")
	}
	if heart() {
		t.Fatal("heart stayed visible while the wheel was moving")
	}
	tt.Advance(time.Second)
	if !heart() {
		t.Fatal("hover did not return under the stationary pointer")
	}

	tt.Scroll(ui.Point{X: x, Y: y}, 0, 58)
	tt.Advance(10 * time.Millisecond)
	tt.MoveTo(ui.Point{X: x + 1, Y: y})
	if heart() {
		t.Fatal("one DIP of pointer motion ended suppression early")
	}
	tt.MoveTo(ui.Point{X: x + 5, Y: y})
	tt.Advance(10 * time.Millisecond)
	if !heart() {
		t.Fatal("intentional pointer motion did not restore hover")
	}
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 58)
	tt.Advance(10 * time.Millisecond)
	assertHoverHidden(t, tt, rest, r)
	tt.Advance(time.Second)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(10 * time.Millisecond)
	assertHoverHidden(t, tt, rest, r)
	if tt.FrameRequested() {
		t.Fatal("settled track hover kept requesting frames")
	}
}

// Moving onto a row reveals its actions immediately and clears them cleanly on leave.
func TestQuietHoverRowActions(t *testing.T) {
	_, tt := quietHoverTrackTester()
	r, ok := tt.Find("Dwell track 2")
	if !ok {
		t.Fatal("test track is missing")
	}
	rest := tt.Image()
	y := r.Y + r.H/2
	tt.MoveTo(ui.Point{X: r.X + 20, Y: y})
	tt.Advance(10 * time.Millisecond)
	if _, ok := tt.Find("喜欢"); !ok {
		t.Fatal("hover did not reveal the heart immediately")
	}
	if _, ok := tt.Find("2"); ok {
		t.Fatal("hover did not replace the track number immediately")
	}
	im := tt.Image()
	slot := image.Rect(int(r.X+12), int(y-8), int(r.X+38), int(y+8))
	bg := im.RGBAAt(slot.Min.X, slot.Min.Y)
	if quietHoverInk(im, slot) == slot.Dx()*slot.Dy()*(int(bg.R)+int(bg.G)+int(bg.B)) {
		t.Fatal("the play icon did not paint in the track number slot")
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(10 * time.Millisecond)
	if _, ok := tt.Find("喜欢"); ok {
		t.Fatal("the unliked heart stayed visible after leaving")
	}
	if _, ok := tt.Find("2"); !ok || tt.FrameRequested() {
		t.Fatal("the number did not restore cleanly after leaving the row")
	}
	assertHoverHidden(t, tt, rest, r)
}

// A row click starts playback even when the pointer has just entered it.
func TestQuietHoverClickBeforeDwell(t *testing.T) {
	a, tt := quietHoverTrackTester()
	r, ok := tt.Find("Dwell track 2")
	if !ok {
		t.Fatal("test track is missing")
	}
	x, y := r.X+20, r.Y+r.H/2
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.ClickAt(ui.Point{X: x, Y: y})
	if tr := a.pl.Current(); tr == nil || tr.ID != 2 || !a.pl.Playing() {
		t.Fatalf("click before dwell did not start the requested track: %v", tr)
	}
}

func quietHoverTrackTester() (*app, *ui.Tester) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 5)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Dwell track %d", i+1)}
	}
	state := &listScrollState{}
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.trackRowsWithState(state, tracks, false, func() {})
	}, 800, 420)
	return a, tt
}

// Queue cover veils appear immediately on hover and clear on leave.
func TestQuietHoverQueueOverlayInstant(t *testing.T) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 6)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Queue dwell %d", i)}
	}
	a.pl.Cue(tracks)
	var list *ui.ScrollState
	lastAt := -1
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.pal.hover = radixSage(false, 6)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.queueTracks(&list, &lastAt, a.pal) })
	}, 520, 420)
	rest := tt.Image()
	row, ok := tt.Find(tracks[2].Name)
	if !ok {
		t.Fatal("test queue track is missing")
	}
	x, y := int(row.X+16), int(row.Y+14)
	clear := rest.RGBAAt(x, y)
	tt.MoveTo(ui.Point{X: row.X + 65, Y: row.Y + row.H/2})
	tt.Advance(10 * time.Millisecond)
	veiled := tt.Image().RGBAAt(x, y)
	if veiled.R >= clear.R {
		t.Fatalf("cover veil did not appear on hover: %v → %v", clear, veiled)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(10 * time.Millisecond)
	if got := tt.Image().RGBAAt(x, y); got != clear || tt.FrameRequested() {
		t.Fatalf("cover veil did not clear and settle: got %v, want %v, frame pending %v", got, clear, tt.FrameRequested())
	}
}

// Queue hover switches immediately between rows and hides while scrolling.
func TestQuietHoverQueueInstant(t *testing.T) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 24)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Queue %d", i)}
	}
	a.pl.Cue(tracks)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(radixSage(true, 1))).Children(func() { a.queuePane() })
	}, 520, 360)
	tt.Advance(time.Second)
	first, okFirst := tt.Find(tracks[4].Name)
	second, okSecond := tt.Find(tracks[3].Name)
	if !okFirst || !okSecond {
		t.Fatal("test queue rows are missing")
	}
	rest := tt.Image()
	tt.MoveTo(ui.Point{X: first.X + 20, Y: first.Y + first.H/2})
	tt.Advance(10 * time.Millisecond)
	assertHoverShown(t, tt, rest, first)
	x, y := second.X+20, second.Y+second.H/2
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Advance(10 * time.Millisecond)
	assertHoverHidden(t, tt, rest, first)
	assertHoverShown(t, tt, rest, second)
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 60)
	tt.Advance(10 * time.Millisecond)
	assertHoverHidden(t, tt, rest, second)
	tt.Advance(time.Second)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(10 * time.Millisecond)
	assertHoverHidden(t, tt, rest, second)
}

// Lyrics stay dim as they pass the pointer, brighten without filling the line, and still seek when clicked.
func TestQuietHoverLyrics(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 400000}})
	lines := make([]lyrics.Line, 24)
	for i := range lines {
		lines[i] = lyrics.Line{At: time.Duration(i) * 10 * time.Second, Text: fmt.Sprintf("Lyric line %02d", i)}
	}
	a.pl.SetLyrics(lines)
	bg := radixSage(true, 1)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Children(func() { a.lyricsPane(a.pl.Current(), 420) })
	}, 540, 420)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: 40, Y: 200}, 0, 280)
	var r ui.Rect
	var line lyrics.Line
	for _, candidate := range lines {
		if bounds, ok := tt.Find(candidate.Text); ok && bounds.Y > 80 && bounds.Y+bounds.H < 340 {
			r, line = bounds, candidate
			break
		}
	}
	if line.Text == "" || a.lyricScroll.Y() <= 0 {
		t.Fatal("lyrics did not scroll into view")
	}
	x, y := r.X+20, r.Y+r.H/2
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 5)
	still, ok := tt.Find(line.Text)
	if !ok {
		t.Fatal("test lyric left the viewport")
	}
	dim := tt.Image()
	tt.Advance(time.Second)
	bright := tt.Image()
	ink := image.Rect(int(still.X)+11, int(still.Y), int(still.X)+220, int(still.Y+still.H))
	if quietHoverInk(bright, ink) <= quietHoverInk(dim, ink) {
		t.Fatal("lyric ink did not brighten after scrolling settled")
	}
	edgeX, edgeY := int(still.X+still.W-24), int(still.Y+still.H/2)
	if bright.RGBAAt(edgeX, edgeY) != dim.RGBAAt(edgeX, edgeY) {
		t.Fatal("lyric hover filled the space after the text")
	}
	tt.Press(ui.Point{X: x, Y: still.Y + still.H/2}, 0)
	tt.Advance(400 * time.Millisecond)
	pressed := tt.Image()
	if got, before := quietHoverInk(pressed, ink), quietHoverInk(bright, ink); got <= before {
		t.Fatalf("lyric ink did not brighten on press: %d vs %d (%v)", got, before, still)
	}
	if pressed.RGBAAt(edgeX, edgeY) != bright.RGBAAt(edgeX, edgeY) {
		t.Fatal("press filled the space after the lyric text")
	}
	tt.Release(ui.Point{X: x, Y: still.Y + still.H/2})
	if got := a.pl.Position(); got != line.At {
		t.Fatalf("lyric click sought to %v, want %v", got, line.At)
	}
}

// The sidebar capsule moves between items and fades on leave over solid, mica and acrylic.
func TestQuietHoverSidebarGlide(t *testing.T) {
	for _, material := range []string{"solid", "mica", "acrylic"} {
		t.Run(material, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.settings.SidebarMaterial = material
			a.route.page = pageHome
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.pal = paletteFor(c.Theme())
				bg := a.pal.sidebar
				switch material {
				case "solid":
					bg = radixGray(a.pal.dark, 3)
				case "mica":
					bg = s.Hex("#202020")
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Children(func() { a.sidebar() })
			}, 240, 480)
			tt.SetDark(true)
			tt.SetVibrancy(material != "solid")
			tt.Frame()
			home, ok := tt.Find("首页")
			if !ok {
				t.Fatal("home sidebar item missing")
			}
			daily, ok := tt.Find("每日推荐")
			if !ok {
				t.Fatal("daily sidebar item missing")
			}
			radio, ok := tt.Find("电台")
			if !ok {
				t.Fatal("radio sidebar item missing")
			}
			rest := tt.Image()
			homeEdgeX, homeEdgeY := int(home.X+4), int(home.Y+home.H/2)
			dailyEdgeX, dailyEdgeY := int(daily.X+4), int(daily.Y+daily.H/2)
			radioEdgeX, radioEdgeY := int(radio.X+4), int(radio.Y+radio.H/2)
			bg := rest.RGBAAt(dailyEdgeX, dailyEdgeY)
			if rest.RGBAAt(homeEdgeX, homeEdgeY) == bg {
				t.Fatalf("selected sidebar item did not stand out from background (%s)", material)
			}

			tt.MoveTo(ui.Point{X: daily.X + 30, Y: daily.Y + daily.H/2})
			tt.Advance(300 * time.Millisecond)
			onDaily := tt.Image()
			if onDaily.RGBAAt(dailyEdgeX, dailyEdgeY) == bg {
				t.Fatalf("glide capsule did not appear on hovered sidebar item (%s)", material)
			}
			if onDaily.RGBAAt(radioEdgeX, radioEdgeY) != bg {
				t.Fatalf("glide capsule unexpectedly lit another sidebar item (%s)", material)
			}

			tt.MoveTo(ui.Point{X: radio.X + 30, Y: radio.Y + radio.H/2})
			assertHoverHidden(t, tt, rest, daily)
			assertHoverShown(t, tt, rest, radio)

			tt.MoveTo(ui.Point{X: 2, Y: 2})
			left := tt.Image()
			if left.RGBAAt(radioEdgeX, radioEdgeY) != bg {
				t.Fatalf("sidebar highlight did not clear after leaving items (%s)", material)
			}
			if tt.FrameRequested() {
				t.Fatalf("settled sidebar hover kept requesting frames (%s)", material)
			}

			settings, hasSettings := tt.Find("设置")
			account, hasAccount := tt.Find("账户")
			if !hasSettings || !hasAccount {
				t.Fatal("sidebar footer controls are missing")
			}
			tt.MoveTo(ui.Point{X: settings.X + 30, Y: settings.Y + settings.H/2})
			assertHoverShown(t, tt, rest, settings)
			tt.MoveTo(ui.Point{X: account.X + 30, Y: account.Y + account.H/2})
			assertHoverHidden(t, tt, rest, settings)
			assertHoverShown(t, tt, rest, account)
		})
	}
}

// Retargeting the hover glide spring mid-sweep preserves momentum without stalling or overshooting;
// previously each row change zeroed velocity and skipped a frame, causing rhythmic jitter.
func TestHoverGlideSpringPreservesVelocityOnRetarget(t *testing.T) {
	omega := 6.64 / listHoverGlideDuration.Seconds()
	const dt = 1.0 / 60.0
	var axis hoverGlideAxis
	axis.set(0)

	prevPos := axis.pos
	targets := []float32{54, 54, 108, 108, 162, 162, 216, 216}
	for i, target := range targets {
		moving := axis.step(target, omega, dt)
		if !moving {
			t.Fatalf("frame %d stopped early at pos=%v (target=%v)", i, axis.pos, target)
		}
		if axis.pos <= prevPos {
			t.Fatalf("frame %d stalled or reversed on retarget: prev=%v got=%v", i, prevPos, axis.pos)
		}
		if i > 0 && axis.vel <= 0 {
			t.Fatalf("frame %d lost forward velocity: vel=%v", i, axis.vel)
		}
		prevPos = axis.pos
	}

	settled := false
	for range 30 {
		moving := axis.step(216, omega, dt)
		if axis.pos > 216.25 {
			t.Fatalf("spring overshot target row: pos=%v", axis.pos)
		}
		if !moving {
			settled = true
			break
		}
	}
	if !settled || axis.pos != 216 || axis.vel != 0 {
		t.Fatalf("spring did not settle cleanly: settled=%v pos=%v vel=%v", settled, axis.pos, axis.vel)
	}
}

// Crossing the gap between sidebar items keeps the hover capsule steady instead of blinking out;
// previously entering a 4 DIP gap immediately faded the capsule and snapped on re-entry.
func TestQuietHoverGapCrossingKeepsCapsuleSteady(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.SidebarMaterial = "solid"
	a.route.page = pageHome
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(radixGray(a.pal.dark, 3))).Children(func() { a.sidebar() })
	}, 240, 480)
	tt.SetDark(true)
	tt.Frame()

	daily := find(t, tt, "每日推荐")
	radio := find(t, tt, "电台")
	rest := tt.Image()
	sx, sy := hoverSample(daily)

	tt.MoveTo(ui.Point{X: daily.X + 30, Y: daily.Y + daily.H/2})
	tt.Advance(300 * time.Millisecond)
	steady := tt.Image().RGBAAt(sx, sy)
	if steady == rest.RGBAAt(sx, sy) {
		t.Fatal("capsule did not appear on initial sidebar item")
	}

	// Pause briefly inside the 4 DIP gap between daily and radio.
	gapY := (daily.Y + daily.H + radio.Y) / 2
	tt.MoveTo(ui.Point{X: daily.X + 30, Y: gapY})
	tt.Advance(16 * time.Millisecond)
	if got := tt.Image().RGBAAt(sx, sy); got != steady {
		t.Fatalf("capsule dimmed while crossing row gap: got %v, want %v", got, steady)
	}

	tt.MoveTo(ui.Point{X: radio.X + 30, Y: radio.Y + radio.H/2})
	assertHoverGlides(t, tt, rest, daily, radio)
}

// Sweeping across the currently playing track glides smoothly past it and fades cleanly when resting on it;
// previously hitting the playing row hard-cut opacity to zero and teleported the capsule.
func TestQuietHoverSweepAcrossPlayingRow(t *testing.T) {
	a, tt := quietHoverTrackTester()
	tracks := make([]qqmusic.Track, 5)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Dwell track %d", i+1)}
	}
	a.pl.Cue(tracks)
	a.pl.Jump(1) // Dwell track 2 is currently playing
	a.refreshView()
	tt.Frame()

	row1 := find(t, tt, "Dwell track 1")
	row2 := find(t, tt, "Dwell track 2")
	row3 := find(t, tt, "Dwell track 3")
	rest := tt.Image()

	tt.MoveTo(ui.Point{X: row1.X + 20, Y: row1.Y + row1.H/2})
	tt.Advance(300 * time.Millisecond)
	// Move onto the playing row: the capsule should fade smoothly rather than hard-cut in zero time.
	tt.MoveTo(ui.Point{X: row2.X + 20, Y: row2.Y + row2.H/2})
	tt.Advance(16 * time.Millisecond)
	if !tt.FrameRequested() {
		t.Fatal("entering the playing row did not smoothly fade the capsule")
	}
	// Continue straight onto row 3 and confirm the capsule glides into row 3 and settles.
	tt.MoveTo(ui.Point{X: row3.X + 20, Y: row3.Y + row3.H/2})
	tt.Advance(400 * time.Millisecond)
	assertHoverHidden(t, tt, rest, row1)
	rx, ry := hoverSample(row3)
	if tt.Image().RGBAAt(rx, ry) == rest.RGBAAt(rx, ry) || tt.FrameRequested() {
		t.Fatal("capsule did not settle on row 3 after sweeping across the playing row")
	}
	// Resting on the playing row must eventually settle to zero idle frames.
	tt.MoveTo(ui.Point{X: row2.X + 20, Y: row2.Y + row2.H/2})
	tt.Advance(300 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("capsule kept requesting frames after settling on the playing row")
	}
}

func hoverSample(r ui.Rect) (int, int) { return int(r.X + 5), int(r.Y + r.H/2) }

func assertHoverShown(t *testing.T, tt *ui.Tester, rest *image.RGBA, r ui.Rect) {
	t.Helper()
	x, y := hoverSample(r)
	if got, want := tt.Image().RGBAAt(x, y), rest.RGBAAt(x, y); got == want {
		t.Fatalf("hover fill did not appear at (%d, %d): %v", x, y, got)
	}
}

func assertHoverHidden(t *testing.T, tt *ui.Tester, rest *image.RGBA, r ui.Rect) {
	t.Helper()
	x, y := hoverSample(r)
	if got, want := tt.Image().RGBAAt(x, y), rest.RGBAAt(x, y); got != want {
		t.Fatalf("hover fill remained visible at (%d, %d): %v, want %v", x, y, got, want)
	}
}

func assertHoverGlides(t *testing.T, tt *ui.Tester, rest *image.RGBA, from, to ui.Rect) {
	t.Helper()
	assertHoverGlideStarted(t, tt, rest, from, to)
	tt.Advance(400 * time.Millisecond)
	assertHoverHidden(t, tt, rest, from)
	x, y := hoverSample(to)
	if tt.Image().RGBAAt(x, y) == rest.RGBAAt(x, y) || tt.FrameRequested() {
		t.Fatal("capsule did not settle on the new row")
	}
}

func assertHoverGlideStarted(t *testing.T, tt *ui.Tester, rest *image.RGBA, from, to ui.Rect) {
	t.Helper()
	x, y := hoverSample(from)
	if tt.Image().RGBAAt(x, y) == rest.RGBAAt(x, y) {
		t.Fatalf("capsule did not start on the previous row at (%d, %d), moving from %v to %v", x, y, from, to)
	}
	tt.Advance(40 * time.Millisecond)
	gapY := int((min(from.Y+from.H, to.Y+to.H) + max(from.Y, to.Y)) / 2)
	gapX := int(from.X + from.W/2)
	if tt.Image().RGBAAt(gapX, gapY) == rest.RGBAAt(gapX, gapY) {
		t.Fatalf("capsule did not pass between rows at (%d, %d), moving from %v to %v", gapX, gapY, from, to)
	}
}

func quietHoverInk(im *image.RGBA, r image.Rectangle) int {
	sum := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			px := im.RGBAAt(x, y)
			sum += int(px.R) + int(px.G) + int(px.B)
		}
	}
	return sum
}
