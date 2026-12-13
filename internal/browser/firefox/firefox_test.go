package firefox

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jonasrdl/bookmark-sync/internal/bookmark"
	"github.com/jonasrdl/bookmark-sync/internal/browser"
)

const schema = `
CREATE TABLE moz_origins (id INTEGER PRIMARY KEY, prefix TEXT NOT NULL, host TEXT NOT NULL,
	frecency INTEGER NOT NULL, recalc_frecency INTEGER NOT NULL DEFAULT 0, alt_frecency INTEGER,
	recalc_alt_frecency INTEGER NOT NULL DEFAULT 0, UNIQUE (prefix, host));
CREATE TABLE moz_places (id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, rev_host LONGVARCHAR,
	visit_count INTEGER DEFAULT 0, hidden INTEGER DEFAULT 0 NOT NULL, typed INTEGER DEFAULT 0 NOT NULL,
	frecency INTEGER DEFAULT -1 NOT NULL, last_visit_date INTEGER, guid TEXT,
	foreign_count INTEGER DEFAULT 0 NOT NULL, url_hash INTEGER DEFAULT 0 NOT NULL, description TEXT,
	preview_image_url TEXT, site_name TEXT, origin_id INTEGER REFERENCES moz_origins(id),
	recalc_frecency INTEGER NOT NULL DEFAULT 0, alt_frecency INTEGER, recalc_alt_frecency INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX moz_places_guid_uniqueindex ON moz_places (guid);
CREATE TABLE moz_bookmarks (id INTEGER PRIMARY KEY, type INTEGER, fk INTEGER DEFAULT NULL, parent INTEGER,
	position INTEGER, title LONGVARCHAR, keyword_id INTEGER, folder_type TEXT, dateAdded INTEGER,
	lastModified INTEGER, guid TEXT, syncStatus INTEGER NOT NULL DEFAULT 0,
	syncChangeCounter INTEGER NOT NULL DEFAULT 1);
CREATE UNIQUE INDEX moz_bookmarks_guid_uniqueindex ON moz_bookmarks (guid);
CREATE TABLE moz_keywords (id INTEGER PRIMARY KEY AUTOINCREMENT, keyword TEXT UNIQUE, place_id INTEGER, post_data TEXT);
INSERT INTO moz_bookmarks (id, type, parent, position, title, guid) VALUES
	(1, 2, 0, 0, '', 'root________'),
	(2, 2, 1, 0, 'menu', 'menu________'),
	(3, 2, 1, 1, 'toolbar', 'toolbar_____'),
	(4, 2, 1, 2, 'tags', 'tags________'),
	(5, 2, 1, 3, 'unfiled', 'unfiled_____'),
	(6, 2, 1, 4, 'mobile', 'mobile______');
INSERT INTO moz_places (id, url, title, guid, foreign_count, url_hash) VALUES
	(1, 'https://www.mozilla.org/', 'Mozilla', 'place1______', 1, 0),
	(2, 'https://visited.example/', 'Visited', 'place2______', 0, 0),
	(3, 'https://tagged.example/', NULL, 'place3______', 2, 0);
INSERT INTO moz_bookmarks (id, type, fk, parent, position, title, dateAdded, guid) VALUES
	(7, 2, NULL, 3, 0, 'Dev', 1690000000000000, 'folder1_____'),
	(8, 1, 1, 7, 0, 'Mozilla', 1690000000000000, 'bm1_________'),
	(9, 3, NULL, 3, 1, NULL, 1690000000000000, 'separator___'),
	(10, 2, NULL, 4, 0, 'mytag', 1690000000000000, 'tag1________'),
	(11, 1, 3, 10, 0, NULL, 1690000000000000, 'tagentry____'),
	(12, 1, 3, 5, 0, NULL, 1690000000000000, 'notitle_____');
`

func setupProfile(t *testing.T) (*Browser, browser.Profile) {
	t.Helper()
	return setupProfileIn(t, t.TempDir())
}

func setupProfileIn(t *testing.T, dir string) (*Browser, browser.Profile) {
	t.Helper()
	profileDir := filepath.Join(dir, "Profiles", "abcd.default-release")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ini := `[Profile1]
Name=default
IsRelative=1
Path=Profiles/efgh.default
Default=1

[Profile0]
Name=default-release
IsRelative=1
Path=Profiles/abcd.default-release

[General]
StartWithLastProfile=1
Version=2

[Install4F96D1932A9F858E]
Default=Profiles/abcd.default-release
Locked=1
`
	if err := os.WriteFile(filepath.Join(dir, "profiles.ini"), []byte(ini), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(profileDir, placesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"https://www.mozilla.org/", "https://visited.example/", "https://tagged.example/"} {
		if _, err := db.Exec("UPDATE moz_places SET url_hash = ? WHERE url = ?", urlHash(u), u); err != nil {
			t.Fatal(err)
		}
	}
	b := NewWithDataDir(dir)
	p, err := browser.FindProfile(b, "")
	if err != nil {
		t.Fatal(err)
	}
	return b, p
}

func TestProfiles(t *testing.T) {
	b, p := setupProfile(t)
	if p.ID != "abcd.default-release" || p.Name != "default-release" {
		t.Errorf("default profile = %+v", p)
	}
	profiles, err := b.Profiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 2 {
		t.Errorf("profiles = %+v", profiles)
	}
	if _, err := browser.FindProfile(b, "DEFAULT"); err != nil {
		t.Error(err)
	}
}

func TestRead(t *testing.T) {
	b, p := setupProfile(t)
	tree, err := b.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Toolbar.Children) != 1 || tree.Toolbar.Children[0].Title != "Dev" {
		t.Fatalf("toolbar = %+v", tree.Toolbar.Children)
	}
	if got := tree.Toolbar.Children[0].Children[0]; got.URL != "https://www.mozilla.org/" || got.Added.Year() != 2023 {
		t.Errorf("bookmark = %+v", got)
	}
	if tree.Count() != 2 || tree.Other.Children[0].URL != "https://tagged.example/" {
		t.Errorf("count = %d", tree.Count())
	}
}

func TestSave(t *testing.T) {
	b, p := setupProfile(t)
	s, err := b.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	src := &bookmark.Tree{
		Toolbar: &bookmark.Node{Folder: true, Children: []*bookmark.Node{
			{Title: "Dev", Folder: true, Children: []*bookmark.Node{
				{Title: "Go", URL: "https://go.dev/"},
				{Title: "Mozilla again", URL: "https://www.mozilla.org"},
			}},
			{Title: "Settings", URL: "chrome://settings"},
			{Title: "Visited", URL: "https://visited.example/"},
		}},
		Other: &bookmark.Node{Folder: true, Children: []*bookmark.Node{
			{Title: "Neu", Folder: true, Children: []*bookmark.Node{
				{Title: "Port", URL: "http://LocalHost:8080/x"},
			}},
		}},
	}
	res := bookmark.Merge(s.Tree(), src, bookmark.Options{Accept: b.Accepts})
	if len(res.Added) != 3 || res.Skipped != 1 {
		t.Fatalf("added %d, skipped %d", len(res.Added), res.Skipped)
	}
	backup, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !browser.Exists(backup) {
		t.Errorf("backup %s missing", backup)
	}

	db, err := sql.Open("sqlite", filepath.Join(p.Path, placesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	type row struct {
		parent, position int64
		title            string
		url, revHost     sql.NullString
		foreignCount     sql.NullInt64
		urlHash          sql.NullInt64
		syncStatus       int64
		guid             string
	}
	rows, err := db.Query(`SELECT b.parent, b.position, b.title, p.url, p.rev_host, p.foreign_count, p.url_hash,
		b.syncStatus, b.guid FROM moz_bookmarks b LEFT JOIN moz_places p ON p.id = b.fk WHERE b.id > 12 ORDER BY b.id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.parent, &r.position, &r.title, &r.url, &r.revHost, &r.foreignCount,
			&r.urlHash, &r.syncStatus, &r.guid); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if len(got) != 4 {
		t.Fatalf("inserted %d rows, want 4", len(got))
	}
	goRow, visited, folder, port := got[0], got[1], got[2], got[3]
	if goRow.parent != 7 || goRow.position != 1 || goRow.url.String != "https://go.dev/" ||
		goRow.revHost.String != "ved.og." || goRow.foreignCount.Int64 != 1 || goRow.urlHash.Int64 != urlHash("https://go.dev/") {
		t.Errorf("go row = %+v", goRow)
	}
	if len(goRow.guid) != 12 || goRow.syncStatus != syncStatusNew {
		t.Errorf("guid/syncStatus = %q/%d", goRow.guid, goRow.syncStatus)
	}
	if visited.parent != 3 || visited.position != 2 || visited.foreignCount.Int64 != 1 {
		t.Errorf("visited row = %+v", visited)
	}
	var places int
	_ = db.QueryRow("SELECT COUNT(*) FROM moz_places WHERE url = 'https://visited.example/'").Scan(&places)
	if places != 1 {
		t.Errorf("%d places for visited url", places)
	}
	if folder.parent != 5 || folder.position != 1 || folder.title != "Neu" || folder.url.Valid {
		t.Errorf("folder row = %+v", folder)
	}
	if port.position != 0 || port.revHost.String != "tsohlacol." {
		t.Errorf("port row = %+v", port)
	}
	var prefix, host string
	if err := db.QueryRow(`SELECT o.prefix, o.host FROM moz_places p JOIN moz_origins o ON o.id = p.origin_id
		WHERE p.url = 'http://LocalHost:8080/x'`).Scan(&prefix, &host); err != nil {
		t.Fatal(err)
	}
	if prefix != "http://" || host != "localhost:8080" {
		t.Errorf("origin = %q %q", prefix, host)
	}
	var lastModified sql.NullInt64
	_ = db.QueryRow("SELECT lastModified FROM moz_bookmarks WHERE id = 7").Scan(&lastModified)
	if !lastModified.Valid {
		t.Error("lastModified of changed folder not updated")
	}

	tree, err := b.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Count() != 5 {
		t.Errorf("count = %d, want 5", tree.Count())
	}
	if res := bookmark.Merge(tree, src, bookmark.Options{Accept: b.Accepts}); len(res.Added) != 0 {
		t.Errorf("second merge added %d", len(res.Added))
	}
}

func TestOpenFailsWhileLocked(t *testing.T) {
	b, p := setupProfile(t)
	// Simulate Firefox' exclusive lock.
	db, err := sql.Open("sqlite", filepath.Join(p.Path, placesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA locking_mode=EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("BEGIN EXCLUSIVE; SELECT 1; COMMIT"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(p); !errors.Is(err, browser.ErrRunning) {
		t.Errorf("err = %v, want ErrRunning", err)
	}
}

func TestSpecialCharactersInPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a b%20c#d")
	b, p := setupProfileIn(t, dir)
	s, err := b.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Tree().Count() != 2 {
		t.Errorf("count = %d", s.Tree().Count())
	}
	if _, err := b.Read(p); err != nil {
		t.Error(err)
	}
}

func TestStaleLockIsIgnored(t *testing.T) {
	b, p := setupProfile(t)
	if err := os.Symlink("127.0.0.1:+999999999", filepath.Join(p.Path, "lock")); err != nil {
		t.Fatal(err)
	}
	s, err := b.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if err := os.Remove(filepath.Join(p.Path, "lock")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fmt.Sprintf("127.0.0.1:+%d", os.Getpid()), filepath.Join(p.Path, "lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(p); !errors.Is(err, browser.ErrRunning) {
		t.Errorf("err = %v, want ErrRunning", err)
	}
}

func TestURLHash(t *testing.T) {
	if h := urlHash("abc"); h != int64(hashString("abc")) || h>>32 != 0 {
		t.Errorf("urlHash(abc) = %d", h)
	}
	h := urlHash("https://example.com/")
	if h>>32 != int64(hashString("https")&0xFFFF) || uint32(h) != hashString("https://example.com/") {
		t.Errorf("urlHash = %x", h)
	}
	golden, a := uint32(0x9E3779B9), uint32('a')
	if got := hashString("a"); got != golden*a {
		t.Errorf("hashString(a) = %d", got)
	}
}

func TestOrigin(t *testing.T) {
	for u, want := range map[string][2]string{
		"https://www.example.com/a":   {"https://", "www.example.com"},
		"file:///Users/me/index.html": {"file:///", ""},
		"javascript:void(0)":          {"javascript:", ""},
	} {
		p, h := origin(u)
		if p != want[0] || h != want[1] {
			t.Errorf("origin(%s) = %q %q, want %q", u, p, h, want)
		}
	}
}
