package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The desktop search field stays mounted and usable across results, tab changes and clearing.
func TestSearchHeaderKeepsFieldMounted(t *testing.T) {
	a := catalogApp()
	a.settings.SearchHistory = []string{"MyGO"}
	a.switchRoot(route{page: pageSearch})
	a.searched = route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if a.searchInput == nil || !a.searchBox.Valid() {
		t.Fatal("empty Search did not mount its input")
	}
	id := a.searchBox.ID()
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Type("草稿")
	if a.searchDraft.Peek() != "草稿" || !a.searchBox.Focused() {
		t.Fatalf("draft %q, focused %v", a.searchDraft.Peek(), a.searchBox.Focused())
	}

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if a.route.query != "MyGO" || a.searchBox.ID() != id || !a.searchBox.Focused() {
		t.Fatalf("Find left route %+v, input %d/%d, focused %v", a.route, id, a.searchBox.ID(), a.searchBox.Focused())
	}
	// Dismiss the suggestions left open from typing before reaching the tabs.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("歌手"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.kind != qqmusic.SearchArtists || a.searchBox.ID() != id {
		t.Fatalf("tab left kind %v, input %d/%d", a.route.kind, id, a.searchBox.ID())
	}

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("新")
	if a.query != "新" || a.searchDraft.Peek() != "新" || a.searchBox.ID() != id {
		t.Fatalf("Find did not select the mounted input: query %q, draft %q, input %d/%d", a.query, a.searchDraft.Peek(), id, a.searchBox.ID())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "新" || !a.searchBox.Focused() {
		t.Fatalf("first Escape should only dismiss suggestions: query %q, focused %v", a.query, a.searchBox.Focused())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "MyGO" || a.searchDraft.Peek() != "MyGO" || a.searchBox.Focused() || a.searchBox.ID() != id {
		t.Fatalf("Escape left query %q, draft %q, focused %v, input %d/%d", a.query, a.searchDraft.Peek(), a.searchBox.Focused(), id, a.searchBox.ID())
	}
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{page: pageSearch}) || !a.searchBox.Valid() || a.searchBox.ID() != id {
		t.Fatalf("clear left route %+v, input %d/%d", a.route, id, a.searchBox.ID())
	}
}
