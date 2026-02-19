package permissions

import (
	"fmt"

	"github.com/bmatcuk/doublestar/v4"
)

// Check validates that all given file paths are allowed by the can_edit glob patterns.
// Returns an error describing the first unauthorized file, or nil if all are allowed.
func Check(files []string, allowedPatterns []string) error {
	for _, file := range files {
		if !IsAllowed(file, allowedPatterns) {
			return fmt.Errorf("file %q is not allowed by can_edit patterns %v", file, allowedPatterns)
		}
	}
	return nil
}

// IsAllowed returns true if the given file path matches at least one of the
// allowed glob patterns. An empty pattern list means no files are allowed.
func IsAllowed(file string, allowedPatterns []string) bool {
	for _, pattern := range allowedPatterns {
		matched, err := doublestar.Match(pattern, file)
		if err != nil {
			continue // skip invalid patterns
		}
		if matched {
			return true
		}
	}
	return false
}

// FilterAllowed returns only the files that match at least one allowed pattern.
func FilterAllowed(files []string, allowedPatterns []string) []string {
	var allowed []string
	for _, file := range files {
		if IsAllowed(file, allowedPatterns) {
			allowed = append(allowed, file)
		}
	}
	return allowed
}
