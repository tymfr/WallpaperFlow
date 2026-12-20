package desktop

import (
	"os"
	"path/filepath"
)

// Go runs tests inside this package. The standalone QA archive instead
// places the same fixtures alongside Checks.exe at its working directory.
func fixturePath(parts ...string) string {
	if _, err := os.Stat(filepath.Join("..", "..", "go.mod")); err == nil {
		return filepath.Join("..", "..", filepath.Join(parts...))
	}
	return filepath.Join(parts...)
}
