package migration

import (
	"path"
	"strings"
)

// NormalizePath normalizes pathStr to a canonical form.
// It replaces backslashes with forward slashes and removes leading/trailing slashes.
func NormalizePath(pathStr string) string {
	canonicalPath := strings.ReplaceAll(pathStr, `\`, `/`)
	cleanPath := path.Clean("/" + canonicalPath)
	rel := strings.TrimPrefix(cleanPath, "/")
	if rel == "." {
		return ""
	}

	return rel
}
