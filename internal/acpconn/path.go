package acpconn

import "strings"

// IsAbsolutePath reports whether path is absolute on Unix or on Windows,
// whichever this program runs on: the peer may be on another system.
func IsAbsolutePath(path string) bool {
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\\`) {
		return true
	}
	return len(path) >= 3 && path[1] == ':' && (path[2] == '\\' || path[2] == '/') &&
		('a' <= path[0]|0x20 && path[0]|0x20 <= 'z')
}
