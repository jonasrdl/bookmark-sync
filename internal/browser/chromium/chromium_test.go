package chromium

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jonasrdl/bookmark-sync/internal/bookmark"
	"github.com/jonasrdl/bookmark-sync/internal/browser"
)

// testdata/Bookmarks was written by Chromium 14x after creating some
// bookmarks through the bookmarks API.
func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/Bookmarks")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func storedChecksum(t *testing.T, data []byte) string {
	t.Helper()
	var v struct {
		Checksum string `json:"checksum"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v.Checksum
}

func TestChecksumMatchesChromium(t *testing.T) {
	data := readFixture(t)
	f, err := parseFile(data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.encode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := storedChecksum(t, out), storedChecksum(t, data); got != want {
		t.Errorf("checksum = %s, want %s (as computed by Chromium)", got, want)
	}

	// Without changes the file content stays the same.
	var before, after any
	_ = json.Unmarshal(data, &before)
	_ = json.Unmarshal(out, &after)
	b1, _ := json.Marshal(before)
	b2, _ := json.Marshal(after)
	if string(b1) != string(b2) {
		t.Errorf("re-encoding changed the file:\n%s\n%s", b1, b2)
	}
}

func TestParseFixture(t *testing.T) {
	f, err := parseFile(readFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	bar := f.tree.Toolbar
	if len(bar.Children) != 2 || !bar.Children[0].Folder || bar.Children[0].Title != "Ordner Ä 🚀" {
		t.Fatalf("unexpected toolbar: %+v", bar.Children)
	}
	if got := bar.Children[0].Children[1].URL; got != "https://example.com/%C3%A4?x=1" {
		t.Errorf("url = %s", got)
	}
	if bar.Children[1].Added.Year() < 2020 {
		t.Errorf("date not parsed: %v", bar.Children[1].Added)
	}
	if f.tree.Count() != 4 {
		t.Errorf("count = %d", f.tree.Count())
	}
}

func setupProfile(t *testing.T, bookmarks []byte) (*Browser, browser.Profile) {
	t.Helper()
	dir := t.TempDir()
	profile := filepath.Join(dir, "Default")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	if bookmarks != nil {
		if err := os.WriteFile(filepath.Join(profile, bookmarksFile), bookmarks, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	localState := `{"profile":{"info_cache":{"Default":{"name":"Work"}},"last_used":"Default"}}`
	if err := os.WriteFile(filepath.Join(dir, localStateFile), []byte(localState), 0o600); err != nil {
		t.Fatal(err)
	}
	b := NewWithDataDir("chromium", "Chromium", dir)
	p, err := browser.FindProfile(b, "")
	if err != nil {
		t.Fatal(err)
	}
	return b, p
}

func TestSaveAddsBookmarks(t *testing.T) {
	b, p := setupProfile(t, readFixture(t))
	if p.Name != "Work" || !p.Default {
		t.Errorf("profile = %+v", p)
	}
	s, err := b.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	src := &bookmark.Tree{
		Toolbar: &bookmark.Node{Folder: true, Children: []*bookmark.Node{
			{Title: "Ordner Ä 🚀", Folder: true, Children: []*bookmark.Node{
				{Title: "Rust", URL: "https://www.rust-lang.org/"},
			}},
			{Title: "New folder", Folder: true, Children: []*bookmark.Node{
				{Title: "Zig", URL: "https://ziglang.org/"},
			}},
			{Title: "Go dup", URL: "https://go.dev/"},
		}},
	}
	res := bookmark.Merge(s.Tree(), src, bookmark.Options{Accept: b.Accepts})
	if len(res.Added) != 2 {
		t.Fatalf("added %d", len(res.Added))
	}
	backup, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" || !browser.Exists(backup) {
		t.Errorf("backup %q missing", backup)
	}

	data, err := os.ReadFile(filepath.Join(p.Path, bookmarksFile))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseFile(data)
	if err != nil {
		t.Fatal(err)
	}
	// The stored checksum must match the content.
	out, _ := f.encode(time.Now())
	if storedChecksum(t, out) != storedChecksum(t, data) {
		t.Error("stored checksum does not match the content")
	}

	ids := map[string]bool{}
	for _, r := range f.tree.Roots() {
		bookmark.Walk(r.Node, func(n *bookmark.Node) {
			if ids[n.ID] {
				t.Errorf("duplicate id %s", n.ID)
			}
			ids[n.ID] = true
			native := n.Native.(map[string]json.RawMessage)
			for _, key := range []string{"guid", "date_added", "type", "name"} {
				if _, ok := native[key]; !ok {
					t.Errorf("node %q has no %s", n.Title, key)
				}
			}
		})
	}
	folder := f.tree.Toolbar.Children[0]
	if len(folder.Children) != 3 || folder.Children[2].Title != "Rust" {
		t.Errorf("folder = %+v", folder.Children)
	}
	// Unknown fields of existing nodes are kept.
	if _, ok := folder.Children[0].Native.(map[string]json.RawMessage)["meta_info"]; !ok {
		t.Error("meta_info of existing bookmark was lost")
	}
	if got := f.tree.Toolbar.Children[2]; got.Title != "New folder" || got.Children[0].URL != "https://ziglang.org/" {
		t.Errorf("new folder = %+v", got)
	}

	// Saving again does not duplicate anything.
	if _, err := s.Save(); err != nil {
		t.Fatal(err)
	}
	tree, err := b.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Count() != 6 {
		t.Errorf("count = %d, want 6", tree.Count())
	}
}

func TestNewBookmarksFile(t *testing.T) {
	b, p := setupProfile(t, nil)
	s, err := b.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	bookmark.Merge(s.Tree(), &bookmark.Tree{Other: &bookmark.Node{Folder: true, Children: []*bookmark.Node{
		{Title: "A", URL: "https://a.example/"},
	}}}, bookmark.Options{})
	backup, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	if backup != "" {
		t.Errorf("backup %q created for a new file", backup)
	}
	tree, err := b.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Other.Children[0].Title != "A" || tree.Other.Children[0].ID != "4" {
		t.Errorf("other = %+v", tree.Other.Children[0])
	}
}

func TestAccountBookmarksAreRead(t *testing.T) {
	b, p := setupProfile(t, readFixture(t))
	account := `{"roots":{"bookmark_bar":{"id":"1","name":"Bar","type":"folder","children":[
		{"id":"5","name":"Account","type":"url","url":"https://account.example/"}]}},"version":1}`
	if err := os.WriteFile(filepath.Join(p.Path, accountBookmarksFile), []byte(account), 0o600); err != nil {
		t.Fatal(err)
	}
	tree, err := b.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Count() != 5 {
		t.Errorf("count = %d, want 5", tree.Count())
	}
}

func TestOpenFailsWhileRunning(t *testing.T) {
	b, p := setupProfile(t, readFixture(t))
	if err := os.Symlink("host-1234", filepath.Join(b.DataDir(), "SingletonLock")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(p); !errors.Is(err, browser.ErrRunning) {
		t.Errorf("err = %v, want ErrRunning", err)
	}
	// Reading still works.
	if _, err := b.Read(p); err != nil {
		t.Error(err)
	}
}

func TestProfilesWithoutLocalState(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Profile 10", "Profile 2", "Default", "System Profile"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if name != "System Profile" {
			_ = os.WriteFile(filepath.Join(dir, name, "Preferences"), []byte("{}"), 0o600)
		}
	}
	profiles, err := NewWithDataDir("x", "X", dir).Profiles()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range profiles {
		ids = append(ids, p.ID)
	}
	if len(ids) != 3 || ids[0] != "Default" || ids[1] != "Profile 2" || ids[2] != "Profile 10" || !profiles[0].Default {
		t.Errorf("profiles = %v", ids)
	}
}

func TestTime(t *testing.T) {
	ts := time.Date(2023, 8, 11, 12, 0, 0, 123000, time.UTC)
	if got := parseTime(formatTime(ts)); !got.Equal(ts) {
		t.Errorf("roundtrip = %v", got)
	}
	if !parseTime("0").IsZero() {
		t.Error("0 should be the zero time")
	}
}
