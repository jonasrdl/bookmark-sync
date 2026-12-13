// Package browser defines the interface that all supported browsers implement
// and contains helpers shared between the implementations.
package browser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jonasrdl/bookmark-sync/internal/bookmark"
)

// ErrRunning is returned when the bookmarks of a browser cannot be changed
// because the browser is currently running.
var ErrRunning = errors.New("browser is running")

// Profile is a browser profile.
type Profile struct {
	ID      string // directory name of the profile
	Name    string // display name
	Path    string // absolute path of the profile directory
	Default bool
}

func (p Profile) String() string {
	if p.Name == "" || p.Name == p.ID {
		return p.ID
	}
	return fmt.Sprintf("%s (%s)", p.Name, p.ID)
}

// Browser is a browser whose bookmarks can be read and written.
type Browser interface {
	// Name is the identifier used on the command line, e.g. "chrome".
	Name() string
	// DisplayName is a human readable name, e.g. "Google Chrome".
	DisplayName() string
	// DataDir is the directory that contains the browser's profiles.
	DataDir() string
	// Profiles lists the profiles of the browser.
	Profiles() ([]Profile, error)
	// Read returns all bookmarks of a profile. It works while the browser is
	// running.
	Read(p Profile) (*bookmark.Tree, error)
	// Open opens the bookmarks of a profile for writing. It fails with
	// ErrRunning if the browser is running.
	Open(p Profile) (Store, error)
	// Accepts reports whether the browser can store a bookmark for the URL.
	Accepts(url string) bool
}

// Store gives write access to the bookmarks of a profile.
type Store interface {
	// Tree returns the bookmarks. New nodes added to the tree (nodes without
	// an ID) are written by Save.
	Tree() *bookmark.Tree
	// Save writes all new nodes. A backup is created before anything is
	// changed; its path is returned.
	Save() (backup string, err error)
	Close() error
}

// FindProfile returns the profile matching name (directory or display name,
// case-insensitive). An empty name selects the default profile.
func FindProfile(b Browser, name string) (Profile, error) {
	profiles, err := b.Profiles()
	if err != nil {
		return Profile{}, err
	}
	if len(profiles) == 0 {
		return Profile{}, fmt.Errorf("no %s profiles found in %s", b.DisplayName(), b.DataDir())
	}
	if name == "" {
		for _, p := range profiles {
			if p.Default {
				return p, nil
			}
		}
		return profiles[0], nil
	}
	for _, p := range profiles {
		if strings.EqualFold(p.ID, name) {
			return p, nil
		}
	}
	for _, p := range profiles {
		if strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("%s profile %q not found (see 'bookmark-sync list-profiles --browser=%s')",
		b.DisplayName(), name, b.Name())
}

// BackupPath returns the path for a timestamped backup of file.
func BackupPath(file string) string {
	return fmt.Sprintf("%s.bookmark-sync-%s.bak", file, time.Now().Format("20060102-150405"))
}

// CopyFile copies src to dst, preserving the file mode.
func CopyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // path comes from the browser profile
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm()) //nolint:gosec // see above
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// WriteFileAtomic writes data to a temporary file next to path and renames it
// to path, so that readers never see a partially written file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // already renamed on success
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Exists reports whether path exists (without following symlinks).
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
