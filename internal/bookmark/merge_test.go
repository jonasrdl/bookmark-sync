package bookmark

import (
	"strings"
	"testing"
	"time"
)

func folder(title string, children ...*Node) *Node {
	return &Node{ID: "x", Title: title, Folder: true, Children: children}
}

func link(title, url string) *Node {
	return &Node{ID: "x", Title: title, URL: url}
}

func titles(n *Node) string {
	var parts []string
	for _, c := range n.Children {
		if c.Folder {
			parts = append(parts, c.Title+"["+titles(c)+"]")
		} else {
			parts = append(parts, c.Title)
		}
	}
	return strings.Join(parts, ",")
}

func TestMerge(t *testing.T) {
	dst := &Tree{
		Toolbar: folder("toolbar",
			link("Go", "https://go.dev/"),
			folder("News", link("HN", "https://news.ycombinator.com/")),
		),
		Other:  folder("other"),
		Mobile: folder("mobile"),
	}
	src := &Tree{
		Toolbar: folder("bar",
			link("Go (dup)", "HTTPS://GO.DEV"), // duplicate, differently spelled
			folder("News",
				link("HN", "https://news.ycombinator.com/"),
				link("LWN", "https://lwn.net/"),
			),
			folder("Empty"),
			folder("OnlyDuplicates", link("Go again", "https://go.dev/")),
			link("Chrome settings", "chrome://settings"),
		),
		Menu:   folder("menu", link("Menu item", "https://example.com/menu")),
		Other:  folder("other", link("Other", "https://example.com/other"), link("Other dup", "https://example.com/other")),
		Mobile: folder("mobile", link("Phone", "https://example.com/phone")),
	}

	opts := Options{Accept: func(u string) bool { return !strings.HasPrefix(u, "chrome:") }}
	res := Merge(dst, src, opts)

	if got, want := titles(dst.Toolbar), "Go,News[HN,LWN]"; got != want {
		t.Errorf("toolbar = %s, want %s", got, want)
	}
	if got, want := titles(dst.Other), "Bookmarks Menu[Menu item],Other"; got != want {
		t.Errorf("other = %s, want %s", got, want)
	}
	if got, want := titles(dst.Mobile), "Phone"; got != want {
		t.Errorf("mobile = %s, want %s", got, want)
	}
	if len(res.Added) != 4 || res.Folders != 1 || res.Skipped != 1 {
		t.Errorf("result = %d added, %d folders, %d skipped", len(res.Added), res.Folders, res.Skipped)
	}
	if res.Added[0].Path != "Toolbar/News" || res.Added[0].Title != "LWN" {
		t.Errorf("first addition = %+v", res.Added[0])
	}
	news := dst.Toolbar.Children[1]
	if !news.Changed || !news.Children[1].IsNew() || news.Children[1].Added.IsZero() {
		t.Errorf("new bookmark not marked correctly: %+v", news)
	}
	if dst.Toolbar.Changed {
		t.Error("toolbar marked as changed although nothing was added directly")
	}

	// A second merge adds nothing.
	if res := Merge(dst, src, opts); len(res.Added) != 0 || res.Folders != 0 {
		t.Errorf("second merge added %d bookmarks, %d folders", len(res.Added), res.Folders)
	}
}

func TestMergeIntoMenu(t *testing.T) {
	dst := &Tree{Toolbar: folder("t"), Menu: folder("m"), Other: folder("o")}
	src := &Tree{Menu: folder("m", link("A", "https://a.example/"))}
	Merge(dst, src, Options{})
	if got := titles(dst.Menu); got != "A" {
		t.Errorf("menu = %s", got)
	}
}

func TestMergeKeepsDates(t *testing.T) {
	added := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dst := &Tree{Toolbar: folder("t")}
	src := &Tree{Toolbar: folder("t",
		&Node{Title: "old", URL: "https://old.example/", Added: added},
		&Node{Title: "undated", URL: "https://new.example/"},
	)}
	Merge(dst, src, Options{Now: func() time.Time { return now }})
	if got := dst.Toolbar.Children[0].Added; !got.Equal(added) {
		t.Errorf("date = %v, want %v", got, added)
	}
	if got := dst.Toolbar.Children[1].Added; !got.Equal(now) {
		t.Errorf("date = %v, want %v", got, now)
	}
}

func TestNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://Example.COM":          "https://example.com/",
		"HTTPS://example.com/Path?q=1": "https://example.com/Path?q=1",
		"\thttps://example.com/a\n":    "https://example.com/a",
		"javascript:alert(1)":          "javascript:alert(1)",
	} {
		if got := NormalizeURL(in); got != want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", in, got, want)
		}
	}
}
