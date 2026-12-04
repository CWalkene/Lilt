package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"

	"github.com/egoist/mygo/ui"
)

// The song list switches hover immediately with no ghosting and suppresses hover and heart while the wheel moves.
func TestQuietHoverTrackList(t *testing.T) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 32)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Track %d", i)}
	}
	state := &listScrollState{}
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = paletteFor(c.Theme())
		a.trackRowsWithState(c, state, tracks, false, func(*ui.Context) {})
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
	tt.Move(other.X+20, other.Y+other.H/2)
	assertHoverShown(t, tt, rest, other)
	tt.Move(x, y)
	assertHoverHidden(t, tt, rest, other)
	assertHoverShown(t, tt, rest, r)
	if tt.FramePending() {
		t.Fatal("instant track hover requested animation frames")
	}
	if !heart() {
		t.Fatal("hover did not reveal the heart")
	}
	if _, ok := tt.Find("3"); ok {
		t.Fatal("hover did not replace the track rank with its play affordance")
	}
	tt.Wheel(x, y, 0, 180)
	tt.Advance(20 * time.Millisecond)
	if state.scroll.Y == 0 {
		t.Fatal("wheel did not scroll the list")
	}
	if heart() {
		t.Fatal("heart stayed visible while the wheel was moving")
	}
	tt.Advance(time.Second)
	if !heart() {
		t.Fatal("hover did not return under the stationary pointer")
	}

	tt.Scroll(x, y, 0, 58)
	tt.Move(x+1, y)
	if heart() {
		t.Fatal("one DIP of pointer motion ended suppression early")
	}
	tt.Move(x+5, y)
	if !heart() {
		t.Fatal("intentional pointer motion did not restore hover")
	}
	tt.Scroll(x, y, 0, 58)
	assertHoverHidden(t, tt, rest, r)
	tt.Advance(time.Second)
	tt.Move(2, 2)
	assertHoverHidden(t, tt, rest, r)
	if tt.FramePending() {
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
	tt.Move(r.X+20, y)
	if _, ok := tt.Find("喜欢"); !ok {
		t.Fatal("heart did not appear immediately on hover")
	}
	if _, ok := tt.Find("2"); ok {
		t.Fatal("the number stayed visible after hovering the row")
	}
	im := tt.Image()
	slot := image.Rect(int(r.X+12), int(y-8), int(r.X+38), int(y+8))
	bg := im.RGBAAt(slot.Min.X, slot.Min.Y)
	if quietHoverInk(im, slot) == slot.Dx()*slot.Dy()*(int(bg.R)+int(bg.G)+int(bg.B)) {
		t.Fatal("the play icon did not paint in the track number slot")
	}
	tt.Move(2, 2)
	if _, ok := tt.Find("喜欢"); ok {
		t.Fatal("the unliked heart stayed visible after leaving the row")
	}
	if _, ok := tt.Find("2"); !ok || tt.FramePending() {
		t.Fatal("the number did not return immediately after leaving the row")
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
	tt.Move(x, y)
	tt.ClickAt(x, y)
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
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = paletteFor(c.Theme())
		a.trackRowsWithState(c, state, tracks, false, func(*ui.Context) {})
	}, 800, 420)
	return a, tt
}

// Queue cover veils appear immediately on hover and clear immediately after leaving.
func TestQuietHoverQueueOverlay(t *testing.T) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 6)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Queue dwell %d", i)}
	}
	a.pl.Cue(tracks)
	var list ui.ListState
	lastAt := -1
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = paletteFor(c.Theme())
		// An opaque placeholder lets us sample the veil independently of the row fill.
		a.pal.hover = radixSage(false, 6)
		ui.Column(c).Fill().Children(func() { a.queueTracks(c, &list, &lastAt, a.pal) })
	}, 520, 420)
	rest := tt.Image()
	row, ok := tt.Find(tracks[2].Name)
	if !ok {
		t.Fatal("test queue track is missing")
	}
	x, y := int(row.X+16), int(row.Y+14)
	clear := rest.RGBAAt(x, y)
	tt.Move(row.X+65, row.Y+row.H/2)
	veiled := tt.Image().RGBAAt(x, y)
	if veiled.R >= clear.R || tt.FramePending() {
		t.Fatalf("cover veil did not appear immediately: %v → %v (frame pending %v)", clear, veiled, tt.FramePending())
	}
	tt.Move(2, 2)
	if got := tt.Image().RGBAAt(x, y); got != clear || tt.FramePending() {
		t.Fatalf("cover veil did not clear immediately: got %v, want %v, frame pending %v", got, clear, tt.FramePending())
	}
}

// Queue hover switches immediately between rows and hides while scrolling or leaving.
func TestQuietHoverQueue(t *testing.T) {
	a := newTestApp()
	tracks := make([]qqmusic.Track, 24)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Queue %d", i)}
	}
	a.pl.Cue(tracks)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(radixSage(true, 1)).Children(func() { a.queuePane(c) })
	}, 520, 360)
	tt.Advance(time.Second)
	first, okFirst := tt.Find(tracks[4].Name)
	second, okSecond := tt.Find(tracks[3].Name)
	if !okFirst || !okSecond {
		t.Fatal("test queue rows are missing")
	}
	rest := tt.Image()
	tt.Move(first.X+20, first.Y+first.H/2)
	x, y := second.X+20, second.Y+second.H/2
	tt.Move(x, y)
	assertHoverSwitches(t, tt, rest, first, second)
	tt.Scroll(x, y, 0, 60)
	assertHoverHidden(t, tt, rest, second)
	tt.Advance(time.Second)
	assertHoverShown(t, tt, rest, second)
	tt.Move(2, 2)
	assertHoverHidden(t, tt, rest, second)
	if tt.FramePending() {
		t.Fatal("settled queue hover kept requesting frames")
	}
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
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(bg).Children(func() { a.lyricsPane(c, a.pl.Current(), 420) })
	}, 540, 420)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	tt.Scroll(40, 200, 0, 280)
	var r ui.Rect
	var line lyrics.Line
	for _, candidate := range lines {
		if bounds, ok := tt.Find(candidate.Text); ok && bounds.Y > 80 && bounds.Y+bounds.H < 340 {
			r, line = bounds, candidate
			break
		}
	}
	if line.Text == "" || a.lyricScroll.Y <= 0 {
		t.Fatal("lyrics did not scroll into view")
	}
	x, y := r.X+20, r.Y+r.H/2
	tt.Scroll(x, y, 0, 5)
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
	if bright.RGBAAt(edgeX, edgeY) != bright.RGBAAt(2, edgeY) {
		t.Fatal("lyric hover filled the space after the text")
	}
	tt.Press(x, still.Y+still.H/2)
	tt.Advance(400 * time.Millisecond)
	pressed := tt.Image()
	if got, before := quietHoverInk(pressed, ink), quietHoverInk(bright, ink); got <= before {
		t.Fatalf("lyric ink did not brighten on press: %d vs %d (%v)", got, before, still)
	}
	if pressed.RGBAAt(edgeX, edgeY) != bright.RGBAAt(edgeX, edgeY) {
		t.Fatal("press filled the space after the lyric text")
	}
	tt.Release(x, still.Y+still.H/2)
	if got := a.pl.Position(); got != line.At {
		t.Fatalf("lyric click sought to %v, want %v", got, line.At)
	}
}

// Each sidebar item highlights independently on hover and fades on leave over solid, mica and acrylic.
func TestQuietHoverSidebar(t *testing.T) {
	for _, material := range []string{"solid", "mica", "acrylic"} {
		t.Run(material, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.settings.SidebarMaterial = material
			a.route.page = pageHome
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = paletteFor(c.Theme())
				bg := a.pal.sidebar
				switch material {
				case "solid":
					bg = radixGray(a.pal.dark, 3)
				case "mica":
					bg = ui.Hex("#202020")
				}
				ui.Column(c).Fill().Background(bg).Children(func() { a.sidebar(c) })
			}, 240, 480)
			tt.SetDark(true)
			tt.SetVibrancy(material != "solid")
			tt.Advance(200 * time.Millisecond)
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

			tt.Move(daily.X+30, daily.Y+daily.H/2)
			onDaily := tt.Image()
			if onDaily.RGBAAt(dailyEdgeX, dailyEdgeY) == bg {
				t.Fatalf("hover fill did not appear on hovered sidebar item (%s)", material)
			}
			if onDaily.RGBAAt(radioEdgeX, radioEdgeY) != bg {
				t.Fatalf("hover fill unexpectedly lit another sidebar item (%s)", material)
			}

			tt.Move(radio.X+30, radio.Y+radio.H/2)
			assertHoverSwitches(t, tt, rest, daily, radio)

			tt.Move(2, 2)
			left := tt.Image()
			if left.RGBAAt(radioEdgeX, radioEdgeY) != bg {
				t.Fatalf("hover fill did not clear immediately after leaving sidebar items (%s)", material)
			}
			if tt.FramePending() {
				t.Fatalf("settled sidebar hover kept requesting frames (%s)", material)
			}
		})
	}
}

func hoverSample(r ui.Rect) (int, int) { return int(r.X + 5), int(r.Y + r.H/2) }

func assertHoverHidden(t *testing.T, tt *ui.Tester, rest *image.RGBA, r ui.Rect) {
	t.Helper()
	x, y := hoverSample(r)
	if got, want := tt.Image().RGBAAt(x, y), rest.RGBAAt(x, y); got != want {
		t.Fatalf("hover remained visible at (%d, %d): %v, want %v", x, y, got, want)
	}
}

func assertHoverShown(t *testing.T, tt *ui.Tester, rest *image.RGBA, r ui.Rect) {
	t.Helper()
	x, y := hoverSample(r)
	if tt.Image().RGBAAt(x, y) == rest.RGBAAt(x, y) {
		t.Fatalf("hover did not appear at (%d, %d)", x, y)
	}
}

func assertHoverSwitches(t *testing.T, tt *ui.Tester, rest *image.RGBA, from, to ui.Rect) {
	t.Helper()
	gapY := int((min(from.Y+from.H, to.Y+to.H) + max(from.Y, to.Y)) / 2)
	gapX := int(from.X + from.W/2)
	if got, want := tt.Image().RGBAAt(gapX, gapY), rest.RGBAAt(gapX, gapY); got != want {
		t.Fatalf("hover painted gap between rows at (%d, %d): %v, want %v", gapX, gapY, got, want)
	}
	assertHoverHidden(t, tt, rest, from)
	assertHoverShown(t, tt, rest, to)
	if tt.FramePending() {
		t.Fatal("instant hover requested extra animation frames")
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
