package chromium

import (
	"os"
	"path/filepath"
	"runtime"
)

// Variant describes a Chromium based browser.
type Variant struct {
	Name        string
	DisplayName string
	// dirs returns the candidate user data directories for the current OS.
	dirs func(env environment) []string
}

type environment struct {
	home         string
	configHome   string // $XDG_CONFIG_HOME on Linux
	localAppData string // %LOCALAPPDATA% on Windows
	goos         string
}

func currentEnvironment() environment {
	home, _ := os.UserHomeDir()
	env := environment{home: home, goos: runtime.GOOS}
	env.configHome = os.Getenv("XDG_CONFIG_HOME")
	if env.configHome == "" {
		env.configHome = filepath.Join(home, ".config")
	}
	env.localAppData = os.Getenv("LOCALAPPDATA")
	if env.localAppData == "" {
		env.localAppData = filepath.Join(home, "AppData", "Local")
	}
	return env
}

// dirs builds the candidate directories from the per OS locations. darwin
// paths are relative to ~/Library/Application Support, linux paths relative
// to $XDG_CONFIG_HOME (or the home directory when they start with "~/") and
// windows paths relative to %LOCALAPPDATA%.
func dirs(darwin, windows string, linux ...string) func(environment) []string {
	return func(env environment) []string {
		switch env.goos {
		case "darwin":
			return []string{filepath.Join(env.home, "Library", "Application Support", darwin)}
		case "windows":
			return []string{filepath.Join(env.localAppData, windows)}
		default:
			out := make([]string, 0, len(linux))
			for _, l := range linux {
				if len(l) > 2 && l[:2] == "~/" {
					out = append(out, filepath.Join(env.home, l[2:]))
				} else {
					out = append(out, filepath.Join(env.configHome, l))
				}
			}
			return out
		}
	}
}

// Variants are all supported Chromium based browsers.
var Variants = []Variant{
	{
		Name:        "chrome",
		DisplayName: "Google Chrome",
		dirs: dirs("Google/Chrome", `Google\Chrome\User Data`,
			"google-chrome", "~/.var/app/com.google.Chrome/config/google-chrome"),
	},
	{
		Name:        "chromium",
		DisplayName: "Chromium",
		dirs: dirs("Chromium", `Chromium\User Data`,
			"chromium", "~/snap/chromium/common/chromium", "~/.var/app/org.chromium.Chromium/config/chromium"),
	},
	{
		Name:        "brave",
		DisplayName: "Brave",
		dirs: dirs("BraveSoftware/Brave-Browser", `BraveSoftware\Brave-Browser\User Data`,
			"BraveSoftware/Brave-Browser", "~/.var/app/com.brave.Browser/config/BraveSoftware/Brave-Browser"),
	},
	{
		Name:        "edge",
		DisplayName: "Microsoft Edge",
		dirs: dirs("Microsoft Edge", `Microsoft\Edge\User Data`,
			"microsoft-edge", "~/.var/app/com.microsoft.Edge/config/microsoft-edge"),
	},
	{
		Name:        "vivaldi",
		DisplayName: "Vivaldi",
		dirs:        dirs("Vivaldi", `Vivaldi\User Data`, "vivaldi", "~/.var/app/com.vivaldi.Vivaldi/config/vivaldi"),
	},
}

// dataDir returns the first existing candidate directory, or the first
// candidate if none exists.
func (v Variant) dataDir(env environment) string {
	candidates := v.dirs(env)
	for _, d := range candidates {
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			return d
		}
	}
	return candidates[0]
}
