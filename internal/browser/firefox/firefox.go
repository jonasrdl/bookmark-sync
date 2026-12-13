// Package firefox reads and writes Firefox bookmarks, which are stored in the
// places.sqlite database of a profile.
package firefox

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/jonasrdl/bookmark-sync/internal/bookmark"
	"github.com/jonasrdl/bookmark-sync/internal/browser"
)

const placesFile = "places.sqlite"

// GUIDs of the root folders.
const (
	guidMenu    = "menu________"
	guidToolbar = "toolbar_____"
	guidUnfiled = "unfiled_____"
	guidMobile  = "mobile______"
)

// Values of moz_bookmarks.type.
const (
	typeBookmark = 1
	typeFolder   = 2
)

// syncStatusNew marks items that Firefox Sync has not uploaded yet.
const syncStatusNew = 1

// Browser is Firefox.
type Browser struct {
	dataDir string
}

// New returns Firefox with the default data directory of the current OS.
func New() *Browser { return &Browser{dataDir: defaultDataDir()} }

// NewWithDataDir returns Firefox with the directory that contains profiles.ini.
func NewWithDataDir(dir string) *Browser { return &Browser{dataDir: dir} }

// Name implements browser.Browser.
func (b *Browser) Name() string { return "firefox" }

// DisplayName implements browser.Browser.
func (b *Browser) DisplayName() string { return "Firefox" }

// DataDir implements browser.Browser.
func (b *Browser) DataDir() string { return b.dataDir }

// Profiles implements browser.Browser.
func (b *Browser) Profiles() ([]browser.Profile, error) { return readProfiles(b.dataDir) }

// Accepts implements browser.Browser. Internal pages of other browsers cannot
// be opened in Firefox.
func (b *Browser) Accepts(u string) bool {
	lower := strings.ToLower(u)
	for _, prefix := range []string{
		"chrome:", "chrome-extension:", "chrome-untrusted:", "devtools:",
		"edge:", "brave:", "vivaldi:", "opera:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}

// Read implements browser.Browser. The database is copied first, because
// Firefox locks it while it is running.
func (b *Browser) Read(p browser.Profile) (*bookmark.Tree, error) {
	path := filepath.Join(p.Path, placesFile)
	if !browser.Exists(path) {
		return nil, fmt.Errorf("%s not found in profile %s", placesFile, p)
	}
	tmp, err := os.MkdirTemp("", "bookmark-sync-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp) //nolint:errcheck // best effort cleanup
	copyPath := filepath.Join(tmp, placesFile)
	if err := browser.CopyFile(path, copyPath); err != nil {
		return nil, err
	}
	// Recent changes may only be in the write-ahead log.
	if browser.Exists(path + "-wal") {
		if err := browser.CopyFile(path+"-wal", copyPath+"-wal"); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", "file:"+copyPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return readTree(db)
}

// Open implements browser.Browser.
func (b *Browser) Open(p browser.Profile) (browser.Store, error) {
	if profileLocked(p.Path) {
		return nil, fmt.Errorf("%w: please quit Firefox first", browser.ErrRunning)
	}
	path := filepath.Join(p.Path, placesFile)
	if !browser.Exists(path) {
		return nil, fmt.Errorf("%s not found in profile %s (start Firefox once to create it)", placesFile, p)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(2000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Firefox holds an exclusive lock on the database while it is running.
	tx, err := db.Begin()
	if err != nil {
		_ = db.Close()
		if isBusy(err) {
			return nil, fmt.Errorf("%w: please quit Firefox first", browser.ErrRunning)
		}
		return nil, err
	}
	_ = tx.Rollback()

	tree, err := readTree(db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &store{db: db, path: path, tree: tree}, nil
}

func isBusy(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "sqlite_busy")
}

func readTree(db *sql.DB) (*bookmark.Tree, error) {
	rows, err := db.Query(`
		SELECT b.id, b.type, b.parent, b.title, b.dateAdded, b.guid, p.url
		FROM moz_bookmarks b
		LEFT JOIN moz_places p ON b.fk = p.id
		WHERE b.type IN (?, ?)
		ORDER BY b.parent, b.position`, typeBookmark, typeFolder)
	if err != nil {
		if isBusy(err) {
			return nil, fmt.Errorf("%w: please quit Firefox first", browser.ErrRunning)
		}
		return nil, fmt.Errorf("reading bookmarks: %w", err)
	}
	defer rows.Close()

	nodes := map[int64]*bookmark.Node{}
	type entry struct {
		id, parent int64
	}
	var order []entry
	roots := map[string]*bookmark.Node{}
	for rows.Next() {
		var (
			id, typ, parent int64
			title, guid, u  sql.NullString
			added           sql.NullInt64
		)
		if err := rows.Scan(&id, &typ, &parent, &title, &added, &guid, &u); err != nil {
			return nil, err
		}
		n := &bookmark.Node{
			ID:     strconv.FormatInt(id, 10),
			Title:  title.String,
			URL:    u.String,
			Folder: typ == typeFolder,
		}
		if added.Valid && added.Int64 > 0 {
			n.Added = time.UnixMicro(added.Int64)
		}
		if !n.Folder && n.URL == "" {
			continue
		}
		nodes[id] = n
		order = append(order, entry{id, parent})
		switch guid.String {
		case guidMenu, guidToolbar, guidUnfiled, guidMobile:
			roots[guid.String] = n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, e := range order {
		if parent, ok := nodes[e.parent]; ok {
			parent.Children = append(parent.Children, nodes[e.id])
		}
	}
	tree := &bookmark.Tree{
		Toolbar: roots[guidToolbar],
		Menu:    roots[guidMenu],
		Other:   roots[guidUnfiled],
		Mobile:  roots[guidMobile],
	}
	if tree.Toolbar == nil || tree.Menu == nil || tree.Other == nil {
		return nil, errors.New("places database has no bookmark root folders")
	}
	return tree, nil
}

type store struct {
	db   *sql.DB
	path string
	tree *bookmark.Tree
}

func (s *store) Tree() *bookmark.Tree { return s.tree }

func (s *store) Close() error { return s.db.Close() }

func (s *store) Save() (string, error) {
	backup := browser.BackupPath(s.path)
	if _, err := s.db.Exec("VACUUM INTO ?", backup); err != nil {
		return "", fmt.Errorf("creating backup: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return backup, err
	}
	w := &writer{tx: tx, now: time.Now()}
	if err := w.loadColumns(); err != nil {
		_ = tx.Rollback()
		return backup, err
	}
	for _, r := range s.tree.Roots() {
		if err := w.folder(r.Node); err != nil {
			_ = tx.Rollback()
			return backup, err
		}
	}
	if err := tx.Commit(); err != nil {
		return backup, err
	}
	// Firefox may have kept a checkpointed WAL; flush our changes into the
	// main database file.
	_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return backup, nil
}

type writer struct {
	tx           *sql.Tx
	now          time.Time
	placeColumns map[string]bool
	hasOrigins   bool
}

func (w *writer) loadColumns() error {
	cols, err := w.columns("moz_places")
	if err != nil {
		return err
	}
	w.placeColumns = cols
	origins, err := w.columns("moz_origins")
	if err != nil {
		return err
	}
	w.hasOrigins = len(origins) > 0
	return nil
}

func (w *writer) columns(table string) (map[string]bool, error) {
	rows, err := w.tx.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

// folder inserts all new descendants of an existing folder.
func (w *writer) folder(n *bookmark.Node) error {
	parentID, err := strconv.ParseInt(n.ID, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid folder id %q", n.ID)
	}
	var pos int64
	if err := w.tx.QueryRow(
		"SELECT COALESCE(MAX(position) + 1, 0) FROM moz_bookmarks WHERE parent = ?", parentID,
	).Scan(&pos); err != nil {
		return err
	}
	for _, c := range n.Children {
		if c.IsNew() {
			if err := w.insert(c, parentID, pos); err != nil {
				return err
			}
			pos++
		}
		if c.Folder {
			if err := w.folder(c); err != nil {
				return err
			}
		}
	}
	if n.Changed {
		if _, err := w.tx.Exec(
			"UPDATE moz_bookmarks SET lastModified = ?, syncChangeCounter = syncChangeCounter + 1 WHERE id = ?",
			w.now.UnixMicro(), parentID,
		); err != nil {
			return err
		}
		n.Changed = false
	}
	return nil
}

func (w *writer) insert(n *bookmark.Node, parent, position int64) error {
	added := n.Added
	if added.IsZero() {
		added = w.now
	}
	var fk any
	typ := typeFolder
	if !n.Folder {
		typ = typeBookmark
		placeID, err := w.place(n)
		if err != nil {
			return fmt.Errorf("adding %s: %w", n.URL, err)
		}
		fk = placeID
	}
	res, err := w.tx.Exec(`
		INSERT INTO moz_bookmarks
			(type, fk, parent, position, title, dateAdded, lastModified, guid, syncStatus, syncChangeCounter)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		typ, fk, parent, position, n.Title, added.UnixMicro(), w.now.UnixMicro(), newGUID(), syncStatusNew)
	if err != nil {
		return fmt.Errorf("adding %q: %w", n.Title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	n.ID = strconv.FormatInt(id, 10)
	if fk != nil {
		// The triggers that maintain foreign_count only exist while Firefox
		// runs, so it has to be updated here.
		_, err = w.tx.Exec(`
			UPDATE moz_places SET foreign_count =
				(SELECT COUNT(*) FROM moz_bookmarks WHERE fk = moz_places.id) +
				(SELECT COUNT(*) FROM moz_keywords WHERE place_id = moz_places.id)
			WHERE id = ?`, fk)
	}
	return err
}

// place returns the moz_places id for the URL of n, creating the entry if
// necessary.
func (w *writer) place(n *bookmark.Node) (int64, error) {
	hash := urlHash(n.URL)
	var id int64
	err := w.tx.QueryRow("SELECT id FROM moz_places WHERE url_hash = ? AND url = ?", hash, n.URL).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	cols := []string{"url", "title", "rev_host", "hidden", "typed", "frecency", "guid", "foreign_count", "url_hash"}
	frecency := -1 // "needs to be recalculated" in older Firefox versions
	if w.placeColumns["recalc_frecency"] {
		frecency = 1
	}
	vals := []any{n.URL, n.Title, revHost(n.URL), 0, 0, frecency, newGUID(), 0, hash}
	for _, c := range []string{"recalc_frecency", "recalc_alt_frecency"} {
		if w.placeColumns[c] {
			cols = append(cols, c)
			vals = append(vals, 1)
		}
	}
	if w.hasOrigins && w.placeColumns["origin_id"] {
		originID, err := w.origin(n.URL)
		if err != nil {
			return 0, err
		}
		if originID > 0 {
			cols = append(cols, "origin_id")
			vals = append(vals, originID)
		}
	}
	// Only fixed column names are formatted into the query.
	query := fmt.Sprintf( //nolint:gosec // see above
		"INSERT INTO moz_places (%s) VALUES (?%s)",
		strings.Join(cols, ", "), strings.Repeat(", ?", len(cols)-1))
	res, err := w.tx.Exec(query, vals...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (w *writer) origin(u string) (int64, error) {
	prefix, host := origin(u)
	if prefix == "" {
		return 0, nil
	}
	if _, err := w.tx.Exec(
		"INSERT OR IGNORE INTO moz_origins (prefix, host, frecency) VALUES (?, ?, 1)", prefix, host,
	); err != nil {
		return 0, err
	}
	var id int64
	err := w.tx.QueryRow("SELECT id FROM moz_origins WHERE prefix = ? AND host = ?", prefix, host).Scan(&id)
	return id, err
}

// newGUID returns a random 12 character GUID as used by Places.
func newGUID() string {
	var b [9]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
