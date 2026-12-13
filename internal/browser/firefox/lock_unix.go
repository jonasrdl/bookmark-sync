//go:build unix

package firefox

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jonasrdl/bookmark-sync/internal/browser"
)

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
	if err != nil {
		return false
	}
	return browser.ProcessAlive(pid)
}
