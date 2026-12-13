//go:build unix

package firefox

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// profileLocked reports whether a running Firefox uses the profile. Firefox
// creates a symlink named "lock" that points to "<ip>:+<pid>".
func profileLocked(profileDir string) bool {
	target, err := os.Readlink(filepath.Join(profileDir, "lock"))
	if err != nil {
		return false
	}
	_, pidStr, ok := strings.Cut(target, "+")
	if !ok {
		return false
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return false
	}
	err = syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
