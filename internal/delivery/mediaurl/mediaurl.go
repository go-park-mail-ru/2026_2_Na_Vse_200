package mediaurl

import (
	"strings"

	"2026_2_Na_Vse_200/internal/models"
)

const Prefix = "/api/v1/media/"

func Path(id *models.MediaFileID) string {
	fileID := strings.TrimSpace(id.String())
	if fileID == "" {
		return ""
	}
	return Prefix + fileID
}

func OptionalPath(id *models.MediaFileID) *string {
	path := Path(id)
	if path == "" {
		return nil
	}
	return &path
}
