package playlist

import (
	"2026_2_Na_Vse_200/internal/delivery/response"
	"2026_2_Na_Vse_200/pkg/models"
	"errors"
	"net/http"
)

//easyjson:json
type shareResponse struct {
	Token string `json:"share_token"`
}

func (h *Handler) share(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	token, err := h.playlists.Share(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, shareResponse{Token: token})
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	if err := h.playlists.Revoke(r.Context(), owner, r.PathValue("id")); err != nil {
		writeError(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) shared(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	token := r.PathValue("token")
	page, err := h.playlists.Shared(r.Context(), token)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	out := newDetail(page)
	if out.CoverURL != nil {
		url := "/api/v1/shared/playlists/" + token + "/cover"
		out.CoverURL = &url
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, out)
}

func (h *Handler) sharedCover(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	file, err := h.playlists.SharedCover(r.Context(), r.PathValue("token"))
	if errors.Is(err, models.ErrMediaFileNotFound) {
		err = models.ErrPlaylistNotFound
	}
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	h.serveCover(w, r, file)
}
