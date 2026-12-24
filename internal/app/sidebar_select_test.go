package app

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func newSidebarPillTester(a *app, width, height float32) *ui.Tester {
	return ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(radixGray(a.pal.dark, 3))).Children(func() { a.sidebar() })
	}, width, height)
}

func pillSample(r ui.Rect) (int, int) {
	return int(r.X + r.W - 8), int(r.Y + r.H/2)
}

func TestSidebarSelectionSwitchesImmediately(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.SidebarMaterial = "solid"
	a.route = route{page: pageHome}
	tt := newSidebarPillTester(a, 240, 480)
	defer tt.Close()
	tt.SetDark(true)
	tt.Frame()

	home := find(t, tt, "首页")
	search := find(t, tt, "搜索")
	charts := find(t, tt, "排行榜")
	hx, hy := pillSample(home)
	cx, cy := pillSample(charts)
	sx, sy := pillSample(search)
	bg := tt.Image().RGBAAt(sx, sy)
	if tt.Image().RGBAAt(hx, hy) == bg {
		t.Fatal("initial sidebar selection did not show a highlight")
	}

	a.route = route{page: pageCharts}
	a.refreshView()
	tt.Frame()
	if tt.Image().RGBAAt(cx, cy) == bg {
		t.Fatal("selection highlight did not appear on the new item in the first frame")
	}
	if tt.Image().RGBAAt(hx, hy) != bg || tt.Image().RGBAAt(sx, sy) != bg {
		t.Fatal("selection highlight left a trail on the old rows")
	}
	if tt.FrameRequested() {
		t.Fatal("switching sidebar items requested an animation frame")
	}
}

func TestSidebarSelectionSettingsAndNowPlaying(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.SidebarMaterial = "solid"
	a.route = route{page: pageHome}
	tt := newSidebarPillTester(a, 240, 480)
	defer tt.Close()
	tt.SetDark(true)
	tt.Frame()

	home := find(t, tt, "首页")
	search := find(t, tt, "搜索")
	settings := find(t, tt, "设置")
	bg := tt.Image().RGBAAt(pillSample(search))
	hx, hy := pillSample(home)

	a.route = route{page: pageSettings}
	a.refreshView()
	tt.Frame()
	sx, sy := pillSample(settings)
	if tt.Image().RGBAAt(sx, sy) == bg {
		t.Fatal("selection highlight did not appear immediately on settings")
	}
	if tt.Image().RGBAAt(hx, hy) != bg {
		t.Fatal("selection highlight left a ghost on the old nav row")
	}
	if tt.FrameRequested() {
		t.Fatal("switching to settings requested an animation frame")
	}

	a.setNowPlaying(true)
	tt.Frame()
	if tt.Image().RGBAAt(sx, sy) != bg {
		t.Fatal("opening Now Playing left the selection highlight visible")
	}
	if tt.FrameRequested() {
		t.Fatal("hidden selection kept requesting frames")
	}
	a.setNowPlaying(false)
	tt.Frame()
	if tt.Image().RGBAAt(sx, sy) == bg {
		t.Fatal("closing Now Playing did not restore the selection highlight")
	}
	if tt.FrameRequested() {
		t.Fatal("restored selection kept requesting frames")
	}
}

// Scrolling the sidebar keeps the highlight attached to the selected row, and
// collapsing its section removes the highlight without leaving it behind.
func TestSidebarSelectionFollowsScrollAndCollapse(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.SidebarMaterial = "solid"
	a.mine = nil
	for i := range 12 {
		a.mine = append(a.mine, qqmusic.Playlist{ID: int64(10 + i), Name: fmt.Sprintf("列表%02d", i+1)})
	}
	a.route = route{page: pagePlaylist, id: 10}
	tt := newSidebarPillTester(a, 240, 700)
	defer tt.Close()
	tt.SetDark(true)
	tt.Frame()

	row := find(t, tt, "列表01")
	other := find(t, tt, "列表03")
	rx, ry := pillSample(row)
	ox, oy := pillSample(other)
	bg := tt.Image().RGBAAt(ox, oy)
	if tt.Image().RGBAAt(rx, ry) == bg {
		t.Fatal("selected playlist row has no highlight")
	}

	a.navScroll.ScrollTo(0, 80)
	tt.Advance(300 * time.Millisecond)
	moved := find(t, tt, "列表01")
	mx, my := pillSample(moved)
	if moved.Y >= row.Y {
		t.Fatalf("sidebar did not scroll: row moved from %v to %v", row.Y, moved.Y)
	}
	if tt.Image().RGBAAt(mx, my) == bg {
		t.Fatal("selection highlight detached from the scrolled playlist row")
	}
	if tt.Image().RGBAAt(rx, ry) != bg {
		t.Fatal("selection highlight remained at the pre-scroll position")
	}
	if tt.FrameRequested() {
		t.Fatal("scrolled sidebar kept requesting frames")
	}

	if err := tt.Click("我的歌单"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(400 * time.Millisecond)
	if _, ok := tt.Find("列表01"); ok {
		t.Fatal("collapsed section still built the selected playlist row")
	}
	if tt.Image().RGBAAt(mx, my) != bg {
		t.Fatal("collapsing left a detached selection highlight")
	}
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("collapsed selection kept requesting frames")
	}

	if err := tt.Click("我的歌单"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(400 * time.Millisecond)
	restored := find(t, tt, "列表01")
	wx, wy := pillSample(restored)
	if tt.Image().RGBAAt(wx, wy) == bg {
		t.Fatal("expanding the section did not restore the selection highlight on its row")
	}
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("restored selection kept requesting frames")
	}
}
