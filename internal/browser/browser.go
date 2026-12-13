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

var ErrRunning = errors.New("browser is running")

type Profile struct {
	ID      string
	Name    string
	Path    string
	Default bool
}

func (p Profile) String() string {
	if p.Name == "" || p.Name == p.ID {
		return p.ID
	}
	return fmt.Sprintf("%s (%s)", p.Name, p.ID)
}

type Browser interface {
	Name() string
	DisplayName() string
	DataDir() string
	Profiles() ([]Profile, error)
	Read(p Profile) (*bookmark.Tree, error)
	Open(p Profile) (Store, error)
	Accepts(url string) bool
}

type Store interface {
	Tree() *bookmark.Tree
	Known() []string
	Save() (backup string, err error)
	Close() error
}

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

func BackupPath(file string) string {
	return fmt.Sprintf("%s.bookmark-sync-%s.bak", file, time.Now().Format("20060102-150405"))
}

func CopyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm()) //nolint:gosec
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck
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

func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
