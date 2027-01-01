package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PickFolder opens the native folder chooser. Cancellation returns an empty path.
func (s *ConfigService) PickFolder(start string) (string, error) {
	if native.Pick == nil {
		return "", errors.New("enter a path on the daemon host")
	}
	return native.Pick(pickerStartDirectory(start), true)
}

// PickFile opens the native file chooser. It returns a path, never file contents.
// Cancellation returns an empty path.
func (s *ConfigService) PickFile(start string) (string, error) {
	if native.Pick == nil {
		return "", errors.New("enter a path on the daemon host")
	}
	return native.Pick(pickerStartDirectory(start), false)
}

// Start beside a file, or at the nearest existing parent of a partially typed
// path. Relative executable names should not resolve against the app's cwd.
func pickerStartDirectory(start string) string {
	start = strings.TrimSpace(start)
	if start == "~" || strings.HasPrefix(start, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		start = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(start, "~"), "/"))
	}
	if !filepath.IsAbs(start) {
		return ""
	}
	for {
		if info, err := os.Stat(start); err == nil && info.IsDir() {
			return start
		}
		parent := filepath.Dir(start)
		if parent == start {
			return ""
		}
		start = parent
	}
}
