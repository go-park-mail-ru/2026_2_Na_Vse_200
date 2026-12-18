package middleware

import "strings"

func logPath(path string) string {
	if strings.Contains(path, "/shared/playlists/") {
		return "/api/v1/shared/playlists/[redacted]"
	}
	return path
}
