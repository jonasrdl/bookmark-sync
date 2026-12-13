package firefox

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jonasrdl/bookmark-sync/internal/browser"
)

// defaultDataDir returns the directory that contains profiles.ini.
func defaultDataDir() string {
	home, _ := os.UserHomeDir()
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{filepath.Join(home, "Library", "Application Support", "Firefox")}
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		candidates = []string{filepath.Join(appData, "Mozilla", "Firefox")}
	default:
		configHome := os.Getenv("XDG_CONFIG_HOME")
		if configHome == "" {
			configHome = filepath.Join(home, ".config")
		}
		candidates = []string{
			filepath.Join(home, ".mozilla", "firefox"),
			filepath.Join(configHome, "mozilla", "firefox"),
			filepath.Join(home, "snap", "firefox", "common", ".mozilla", "firefox"),
			filepath.Join(home, ".var", "app", "org.mozilla.firefox", ".mozilla", "firefox"),
		}
	}
	for _, c := range candidates {
		if browser.Exists(filepath.Join(c, "profiles.ini")) {
			return c
		}
	}
	return candidates[0]
}

type iniSection struct {
	name   string
	values map[string]string
}

func parseINI(path string) ([]iniSection, error) {
	f, err := os.Open(path) //nolint:gosec // path is inside the Firefox data directory
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var sections []iniSection
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			sections = append(sections, iniSection{name: line[1 : len(line)-1], values: map[string]string{}})
		case len(sections) > 0:
			if k, v, ok := strings.Cut(line, "="); ok {
				sections[len(sections)-1].values[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	return sections, scanner.Err()
}

// readProfiles parses profiles.ini in dataDir. The default profile is the one
// of the [Install...] section (used by Firefox 67 and later) or the profile
// marked with Default=1.
func readProfiles(dataDir string) ([]browser.Profile, error) {
	sections, err := parseINI(filepath.Join(dataDir, "profiles.ini"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	installDefault := ""
	for _, s := range sections {
		if strings.HasPrefix(s.name, "Install") && s.values["Default"] != "" {
			installDefault = s.values["Default"]
			break
		}
	}

	var profiles []browser.Profile
	legacyDefault := -1
	for _, s := range sections {
		if !strings.HasPrefix(s.name, "Profile") || s.values["Path"] == "" {
			continue
		}
		rel := s.values["Path"]
		path := rel
		if s.values["IsRelative"] != "0" {
			path = filepath.Join(dataDir, filepath.FromSlash(rel))
		}
		name := s.values["Name"]
		if name == "" {
			name = filepath.Base(rel)
		}
		if s.values["Default"] == "1" && legacyDefault < 0 {
			legacyDefault = len(profiles)
		}
		profiles = append(profiles, browser.Profile{
			ID:      filepath.Base(rel),
			Name:    name,
			Path:    path,
			Default: installDefault != "" && rel == installDefault,
		})
	}

	hasDefault := false
	for _, p := range profiles {
		hasDefault = hasDefault || p.Default
	}
	if !hasDefault && len(profiles) > 0 {
		if legacyDefault < 0 {
			legacyDefault = 0
		}
		profiles[legacyDefault].Default = true
	}
	return profiles, nil
}
