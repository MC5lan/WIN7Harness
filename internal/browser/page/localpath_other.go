//go:build !windows

package page

import "path/filepath"

func normalizeExistingPath(path string) string {
	return filepath.Clean(path)
}

func normalizeExistingPathTree(path string) string {
	return filepath.Clean(path)
}
