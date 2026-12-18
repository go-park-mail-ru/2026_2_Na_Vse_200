package app

import (
	"strings"

	"2026_2_Na_Vse_200/pkg/mediaurl"
	"2026_2_Na_Vse_200/pkg/models"
)

func rpcMediaFileID(id, legacyURL string) *models.MediaFileID {
	if id == "" {
		var ok bool
		id, ok = strings.CutPrefix(legacyURL, mediaurl.Prefix)
		if !ok || id == "" {
			return nil
		}
	}
	fileID := models.MediaFileID(id)
	return &fileID
}
