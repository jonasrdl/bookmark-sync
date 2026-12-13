// Package chromium reads and writes the bookmarks of Chromium based browsers
// (Chrome, Chromium, Brave, Edge, Vivaldi).
package chromium

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jonasrdl/bookmark-sync/internal/bookmark"
	"github.com/jonasrdl/bookmark-sync/internal/browser"
)

const (
	bookmarksFile        = "Bookmarks"
	accountBookmarksFile = "AccountBookmarks"
	localStateFile       = "Local State"
	defaultProfile       = "Default"
)

// Keys of the permanent folders in the Bookmarks file.
const (
	rootToolbar = "bookmark_bar"
	rootOther   = "other"
	rootMobile  = "synced"
)

// Browser is a Chromium based browser.
type Browser struct {
	name, displayName string
	dataDir           string
}

// New returns the browser for a variant, using the default data directory of
// the current OS.
func New(v Variant) *Browser {
	return &Browser{name: v.Name, displayName: v.DisplayName, dataDir: v.dataDir(currentEnvironment())}
}

// NewWithDataDir returns a browser that uses the given user data directory.
func NewWithDataDir(name, displayName, dataDir string) *Browser {
	return &Browser{name: name, displayName: displayName, dataDir: dataDir}
}

// Name implements browser.Browser.
func (b *Browser) Name() string { return b.name }

// DisplayName implements browser.Browser.
func (b *Browser) DisplayName() string { return b.displayName }

// DataDir implements browser.Browser.
func (b *Browser) DataDir() string { return b.dataDir }

// Accepts implements browser.Browser.
func (b *Browser) Accepts(u string) bool {
	lower := strings.ToLower(u)
	for _, prefix := range []string{"place:", "moz-extension:", "about:"} {
		if strings.HasPrefix(lower, prefix) {
			return lower == "about:blank"
		}
	}
	return true
}

// Profiles implements browser.Browser. Profiles are taken from the
// "Local State" file; if it does not exist, profile directories are detected
// by their content.
func (b *Browser) Profiles() ([]browser.Profile, error) {
	data, err := os.ReadFile(filepath.Join(b.dataDir, localStateFile))
	switch {
	case err == nil:
		return b.profilesFromLocalState(data)
	case errors.Is(err, os.ErrNotExist):
		return b.scanProfiles()
	default:
		return nil, err
	}
}

func (b *Browser) profilesFromLocalState(data []byte) ([]browser.Profile, error) {
	var state struct {
		Profile struct {
			InfoCache map[string]struct {
				Name string `json:"name"`
			} `json:"info_cache"`
			LastUsed string `json:"last_used"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", localStateFile, err)
	}
	def := state.Profile.LastUsed
	if _, ok := state.Profile.InfoCache[def]; !ok {
		def = defaultProfile
	}
	profiles := make([]browser.Profile, 0, len(state.Profile.InfoCache))
	for id, info := range state.Profile.InfoCache {
		profiles = append(profiles, browser.Profile{
			ID:      id,
			Name:    info.Name,
			Path:    filepath.Join(b.dataDir, id),
			Default: id == def,
		})
	}
	if len(profiles) == 0 {
		return b.scanProfiles()
	}
	sortProfiles(profiles)
	return profiles, nil
}

func (b *Browser) scanProfiles() ([]browser.Profile, error) {
	entries, err := os.ReadDir(b.dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var profiles []browser.Profile
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(b.dataDir, e.Name())
		if !browser.Exists(filepath.Join(dir, bookmarksFile)) && !browser.Exists(filepath.Join(dir, "Preferences")) {
			continue
		}
		profiles = append(profiles, browser.Profile{ID: e.Name(), Name: e.Name(), Path: dir})
	}
	sortProfiles(profiles)
	if len(profiles) > 0 {
		profiles[0].Default = true
	}
	return profiles, nil
}

// sortProfiles sorts "Default" first, then "Profile 2" before "Profile 10".
func sortProfiles(profiles []browser.Profile) {
	rank := func(id string) (int, string) {
		if id == defaultProfile {
			return -1, ""
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "Profile ")); err == nil {
			return n, ""
		}
		return 1 << 30, id
	}
	sort.Slice(profiles, func(i, j int) bool {
		ri, si := rank(profiles[i].ID)
		rj, sj := rank(profiles[j].ID)
		if ri != rj {
			return ri < rj
		}
		return si < sj
	})
}

// Read implements browser.Browser. Bookmarks stored in the account storage
// (bookmarks of a signed in Google account that are not synced to the
// device) are included.
func (b *Browser) Read(p browser.Profile) (*bookmark.Tree, error) {
	f, err := readFile(filepath.Join(p.Path, bookmarksFile))
	if err != nil {
		return nil, err
	}
	tree := f.tree
	account, err := readFile(filepath.Join(p.Path, accountBookmarksFile))
	if err != nil {
		return nil, err
	}
	if account.exists {
		bookmark.Merge(tree, account.tree, bookmark.Options{})
	}
	return tree, nil
}

// Open implements browser.Browser.
func (b *Browser) Open(p browser.Profile) (browser.Store, error) {
	if b.running() {
		return nil, fmt.Errorf("%w: please quit %s first", browser.ErrRunning, b.displayName)
	}
	if !browser.Exists(p.Path) {
		return nil, fmt.Errorf("profile directory %s does not exist", p.Path)
	}
	path := filepath.Join(p.Path, bookmarksFile)
	f, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return &store{browser: b, path: path, file: f}, nil
}

// running reports whether the browser holds the lock of its user data
// directory.
func (b *Browser) running() bool {
	// SingletonLock is a symlink on macOS and Linux, lockfile is used on Windows.
	return browser.Exists(filepath.Join(b.dataDir, "SingletonLock")) ||
		browser.Exists(filepath.Join(b.dataDir, "lockfile"))
}

type store struct {
	browser *Browser
	path    string
	file    *file
}

func (s *store) Tree() *bookmark.Tree { return s.file.tree }

func (s *store) Close() error { return nil }

func (s *store) Save() (string, error) {
	data, err := s.file.encode(time.Now())
	if err != nil {
		return "", err
	}
	var backup string
	if s.file.exists {
		backup = browser.BackupPath(s.path)
		if err := browser.CopyFile(s.path, backup); err != nil {
			return "", fmt.Errorf("creating backup: %w", err)
		}
	}
	if err := browser.WriteFileAtomic(s.path, data, 0o600); err != nil {
		return backup, err
	}
	s.file.exists = true
	return backup, nil
}

// file is a parsed Bookmarks file. Unknown fields are kept, so that writing
// the file back does not lose any information.
type file struct {
	exists bool
	top    map[string]json.RawMessage
	roots  map[string]json.RawMessage
	tree   *bookmark.Tree
}

func readFile(path string) (*file, error) {
	data, err := os.ReadFile(path) //nolint:gosec // path is inside the browser profile
	if errors.Is(err, os.ErrNotExist) {
		return newFile(), nil
	}
	if err != nil {
		return nil, err
	}
	f, err := parseFile(data)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return f, nil
}

// newFile returns an empty bookmarks file as created by a new profile.
func newFile() *file {
	root := func(id, name, guid string) *bookmark.Node {
		return &bookmark.Node{
			ID: id, Title: name, Folder: true,
			Native: map[string]json.RawMessage{
				"guid": mustJSON(guid), "id": mustJSON(id), "name": mustJSON(name), "type": mustJSON("folder"),
				"date_added": mustJSON("0"), "date_modified": mustJSON("0"), "date_last_used": mustJSON("0"),
			},
		}
	}
	return &file{
		top:   map[string]json.RawMessage{"version": mustJSON(1)},
		roots: map[string]json.RawMessage{},
		tree: &bookmark.Tree{
			Toolbar: root("1", "Bookmarks bar", "0bc5d13f-2cba-5d74-951f-3f233fe6c908"),
			Other:   root("2", "Other bookmarks", "82b081ec-3dd3-529c-8475-ab6c344590dd"),
			Mobile:  root("3", "Mobile bookmarks", "4cf2e351-0e85-532b-bb37-df045d8f8d0f"),
		},
	}
}

func parseFile(data []byte) (*file, error) {
	f := &file{exists: true}
	if err := json.Unmarshal(data, &f.top); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(f.top["roots"], &f.roots); err != nil {
		return nil, fmt.Errorf("roots: %w", err)
	}
	empty := newFile().tree
	f.tree = &bookmark.Tree{}
	for key, dst := range map[string]**bookmark.Node{
		rootToolbar: &f.tree.Toolbar, rootOther: &f.tree.Other, rootMobile: &f.tree.Mobile,
	} {
		raw, ok := f.roots[key]
		if !ok {
			continue
		}
		n, err := parseNode(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		*dst = n
	}
	// Make sure all permanent folders exist.
	if f.tree.Toolbar == nil {
		f.tree.Toolbar = empty.Toolbar
	}
	if f.tree.Other == nil {
		f.tree.Other = empty.Other
	}
	if f.tree.Mobile == nil {
		f.tree.Mobile = empty.Mobile
	}
	return f, nil
}

func parseNode(raw json.RawMessage) (*bookmark.Node, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	var id, name, typ, u, added string
	for key, dst := range map[string]*string{"id": &id, "name": &name, "type": &typ, "url": &u, "date_added": &added} {
		if v, ok := m[key]; ok {
			if err := json.Unmarshal(v, dst); err != nil {
				return nil, fmt.Errorf("field %s: %w", key, err)
			}
		}
	}
	n := &bookmark.Node{ID: id, Title: name, URL: u, Folder: typ == "folder", Added: parseTime(added), Native: m}
	if !n.Folder {
		return n, nil
	}
	var children []json.RawMessage
	if v, ok := m["children"]; ok {
		if err := json.Unmarshal(v, &children); err != nil {
			return nil, fmt.Errorf("children of %q: %w", name, err)
		}
	}
	for _, c := range children {
		child, err := parseNode(c)
		if err != nil {
			return nil, err
		}
		n.Children = append(n.Children, child)
	}
	return n, nil
}

// encode serializes the file and recomputes its checksum. New nodes get an ID.
func (f *file) encode(now time.Time) ([]byte, error) {
	e := &encoder{sum: newChecksum(), now: now}
	for _, r := range f.tree.Roots() {
		bookmark.Walk(r.Node, func(n *bookmark.Node) {
			if id, err := strconv.ParseInt(n.ID, 10, 64); err == nil && id >= e.nextID {
				e.nextID = id + 1
			}
		})
	}
	if e.nextID < 4 {
		e.nextID = 4 // IDs 1-3 are used by the permanent folders.
	}

	roots := make(map[string]any, len(f.roots))
	for k, v := range f.roots {
		roots[k] = v
	}
	// The checksum covers the permanent folders in this order.
	for _, r := range []struct {
		key  string
		node *bookmark.Node
	}{{rootToolbar, f.tree.Toolbar}, {rootOther, f.tree.Other}, {rootMobile, f.tree.Mobile}} {
		roots[r.key] = e.node(r.node)
	}

	top := make(map[string]any, len(f.top))
	for k, v := range f.top {
		top[k] = v
	}
	top["roots"] = roots
	top["checksum"] = e.sum.String()
	if _, ok := top["version"]; !ok {
		top["version"] = 1
	}
	return json.MarshalIndent(top, "", "   ")
}

type encoder struct {
	nextID int64
	sum    *checksum
	now    time.Time
}

func (e *encoder) node(n *bookmark.Node) map[string]any {
	out := map[string]any{}
	if native, ok := n.Native.(map[string]json.RawMessage); ok {
		for k, v := range native {
			out[k] = v
		}
	} else {
		n.ID = strconv.FormatInt(e.nextID, 10)
		e.nextID++
		added := n.Added
		if added.IsZero() {
			added = e.now
		}
		out["id"] = n.ID
		out["guid"] = newGUID()
		out["name"] = n.Title
		out["date_added"] = formatTime(added)
		out["date_last_used"] = "0"
		if n.Folder {
			out["type"] = "folder"
			out["date_modified"] = formatTime(e.now)
		} else {
			out["type"] = "url"
			out["url"] = n.URL
		}
	}
	if n.Changed && n.Folder {
		out["date_modified"] = formatTime(e.now)
	}

	if !n.Folder {
		e.sum.urlNode(n.ID, n.Title, n.URL)
		n.Native = rawMap(out)
		return out
	}
	e.sum.folderNode(n.ID, n.Title)
	children := make([]any, 0, len(n.Children))
	for _, c := range n.Children {
		children = append(children, e.node(c))
	}
	out["children"] = children
	n.Native = rawMap(out)
	n.Changed = false
	return out
}

// rawMap converts the fields of an encoded node back to raw JSON, so that the
// node is treated as an existing node by later saves.
func rawMap(m map[string]any) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		if k == "children" {
			continue
		}
		if raw, ok := v.(json.RawMessage); ok {
			out[k] = raw
		} else {
			out[k] = mustJSON(v)
		}
	}
	return out
}

func mustJSON(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// Chromium stores times as microseconds since 1601-01-01 UTC.
const windowsEpochOffset = 11644473600 * 1000 * 1000

func parseTime(s string) time.Time {
	us, err := strconv.ParseInt(s, 10, 64)
	if err != nil || us <= windowsEpochOffset {
		return time.Time{}
	}
	return time.UnixMicro(us - windowsEpochOffset)
}

func formatTime(t time.Time) string {
	return strconv.FormatInt(t.UnixMicro()+windowsEpochOffset, 10)
}

// newGUID returns a random version 4 UUID.
func newGUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
