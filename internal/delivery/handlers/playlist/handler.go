package playlist

import (
	"bytes"
	"context"

	"errors"
	"github.com/mailru/easyjson"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"slices"
	"uuid"

	"2026_2_Na_Vse_200/internal/delivery/handlers/home"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/delivery/response"
	playlistusecase "2026_2_Na_Vse_200/internal/usecase/playlist"
	"2026_2_Na_Vse_200/pkg/models"
	"github.com/rs/zerolog"
)

const (
	_coverLimit = 2 << 20
	_bodyLimit  = _coverLimit + (1 << 20)
)

type Usecase interface {
	Share(context.Context, models.UserID, string) (string, error)
	Revoke(context.Context, models.UserID, string) error
	Shared(context.Context, string) (models.PlaylistPage, error)
	SharedCover(context.Context, string) (models.MediaFile, error)

	List(context.Context, models.UserID) ([]models.PlaylistPage, error)
	Get(context.Context, models.UserID, string) (models.PlaylistPage, error)
	Save(context.Context, models.UserID, string, models.PlaylistInput) (models.PlaylistPage, error)
	Import(context.Context, models.UserID, playlistusecase.ImportInput) (models.PlaylistImportResult, error)
	ChangeTracks(context.Context, models.UserID, string, models.PlaylistTrackChange) (models.PlaylistPage, error)
	Delete(context.Context, models.UserID, string) error
	Cover(context.Context, models.UserID, string, string) (models.MediaFile, error)
}

// Blobs opens playlist covers from storage.
type Blobs interface {
	Open(string) (*os.File, error)
}

// Handler serves the authenticated playlist API.
type Handler struct {
	playlists Usecase
	blobs     Blobs
}

// New creates a playlist handler.
func New(playlists Usecase, blobs Blobs) *Handler {
	return &Handler{playlists: playlists, blobs: blobs}
}

//go:generate go run github.com/mailru/easyjson/easyjson -pkg -disallow_unknown_fields -output_filename playlist_easyjson.go .

//easyjson:json
type card struct {
	ID         models.PlaylistID `json:"id"`
	Name       string            `json:"name"`
	CoverURL   *string           `json:"cover_url"`
	TrackCount int               `json:"track_count"`
}

//easyjson:json
type detail struct {
	card

	Description string               `json:"description"`
	Tracks      []home.TrackResponse `json:"tracks"`
}

//easyjson:json
type ownerDetail struct {
	detail
	IsShared bool `json:"is_shared"`
}

func newOwnerDetail(p models.PlaylistPage) ownerDetail {
	return ownerDetail{detail: newDetail(p), IsShared: p.IsShared}
}

func newCard(p models.PlaylistPage) card {
	item := card{ID: p.ID, Name: p.Title, TrackCount: p.TrackCount}
	if p.CoverFileID != nil {
		url := "/api/v1/playlists/" + string(p.ID) + "/cover/" + string(*p.CoverFileID)
		item.CoverURL = &url
	}
	return item
}

func newDetail(p models.PlaylistPage) detail {
	return detail{
		card:        newCard(p),
		Description: p.Description,
		Tracks:      home.NewTrackResponses(p.Tracks),
	}
}

func (h *Handler) Register(mux *http.ServeMux, auth middleware.Middleware) {
	register := func(pattern string, action func(http.ResponseWriter, *http.Request, models.UserID)) {
		mux.Handle(pattern, auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, ok := middleware.SessionFromContext(r.Context())
			if !ok {
				response.WriteError(r.Context(), w, http.StatusUnauthorized, models.CodeUnauthorized, models.MsgUnauthorized)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			action(w, r, session.UserID)
		})))
	}
	register("POST /api/v1/playlists/{id}/share", h.share)
	register("DELETE /api/v1/playlists/{id}/share", h.revoke)
	mux.HandleFunc("GET /api/v1/shared/playlists/{token}", h.shared)
	mux.HandleFunc("GET /api/v1/shared/playlists/{token}/cover", h.sharedCover)
	register("GET /api/v1/playlists", h.list)
	register("GET /api/v1/playlists/{id}", h.get)
	register("POST /api/v1/playlists", h.save)
	register("PUT /api/v1/playlists/{id}", h.save)
	register("DELETE /api/v1/playlists/{id}", h.delete)
	register("POST /api/v1/playlists/import", h.importPlaylist)
	register("POST /api/v1/playlists/{id}/tracks", h.addTracks)
	register("DELETE /api/v1/playlists/{id}/tracks/{trackId}", h.removeTrack)
	register("GET /api/v1/playlists/{id}/cover/{fileId}", h.cover)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	playlists, err := h.playlists.List(r.Context(), owner)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	cards := make([]card, 0, len(playlists))
	for _, playlist := range playlists {
		cards = append(cards, newCard(playlist))
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, listResponse{Playlists: cards})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	playlist, err := h.playlists.Get(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, newOwnerDetail(playlist))
}

func (h *Handler) save(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	form, err := parseForm(w, r)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	id := r.PathValue("id")
	playlist, err := h.playlists.Save(r.Context(), owner, id, form.Playlist)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	response.WriteJSON(r.Context(), w, status, newOwnerDetail(playlist))
}

func (h *Handler) importPlaylist(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	form, err := parseForm(w, r)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	result, err := h.playlists.Import(r.Context(), owner, form)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}
	response.WriteJSON(r.Context(), w, status, importResponse{Playlist: newOwnerDetail(result.Playlist), Skipped: result.SkippedTrackIDs})
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	if err := h.playlists.Delete(r.Context(), owner, r.PathValue("id")); err != nil {
		writeError(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) addTracks(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	var input tracksRequest
	if err := decodeJSON(http.MaxBytesReader(w, r.Body, 1<<20), &input); err != nil {
		writeError(r.Context(), w, err)
		return
	}
	if input.IDs == nil {
		writeError(r.Context(), w, requestError{message: "Передайте список track_ids."})
		return
	}
	if slices.Contains(input.IDs, "") {
		writeError(r.Context(), w, requestError{message: "Некорректный список track_ids."})
		return
	}
	h.changeTracks(w, r, owner, models.PlaylistTrackChange{Add: input.IDs})
}

func (h *Handler) removeTrack(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	id, err := uuid.Parse(r.PathValue("trackId"))
	if err != nil {
		writeError(r.Context(), w, models.ErrTrackNotFound)
		return
	}
	h.changeTracks(w, r, owner, models.PlaylistTrackChange{Remove: models.TrackID(id.String())})
}

func (h *Handler) changeTracks(
	w http.ResponseWriter,
	r *http.Request,
	owner models.UserID,
	change models.PlaylistTrackChange,
) {
	page, err := h.playlists.ChangeTracks(r.Context(), owner, r.PathValue("id"), change)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, newOwnerDetail(page))
}

func (h *Handler) cover(w http.ResponseWriter, r *http.Request, owner models.UserID) {
	fileID, err := uuid.Parse(r.PathValue("fileId"))
	if err != nil {
		writeError(r.Context(), w, models.ErrPlaylistNotFound)
		return
	}
	file, err := h.playlists.Cover(r.Context(), owner, r.PathValue("id"), fileID.String())
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	h.serveCover(w, r, file)
}
func (h *Handler) serveCover(w http.ResponseWriter, r *http.Request, file models.MediaFile) {
	body, err := h.blobs.Open(file.StorageKey)
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	defer body.Close()
	info, err := body.Stat()
	if err != nil {
		writeError(r.Context(), w, err)
		return
	}
	w.Header().Set("Content-Type", file.MIMEType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), body)
}

func parseForm(w http.ResponseWriter, r *http.Request) (playlistusecase.ImportInput, error) {
	r.Body = http.MaxBytesReader(w, r.Body, _bodyLimit)
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind == "multipart/form-data" {
		return parseMultipartForm(r)
	}
	return parseJSONForm(r.Body)
}

func parseMultipartForm(r *http.Request) (playlistusecase.ImportInput, error) {
	var form playlistusecase.ImportInput
	if err := r.ParseMultipartForm(_bodyLimit); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return form, err
		}
		return form, requestError{message: "Не удалось прочитать поля плейлиста."}
	}
	defer r.MultipartForm.RemoveAll()

	form.Playlist.Name = r.FormValue("name")
	form.Playlist.Description = r.FormValue("description")
	form.LegacyID = r.FormValue("legacy_id")
	form.SourceAccountID = r.FormValue("source_account_id")
	if raw := r.FormValue("track_ids"); raw != "" {
		if err := easyjson.Unmarshal([]byte(raw), (*trackIDs)(&form.TrackIDs)); err != nil || slices.Contains(form.TrackIDs, "") {
			return form, requestError{message: "Некорректный список track_ids."}
		}
	}
	if len(r.MultipartForm.File["cover"]) == 0 {
		return form, nil
	}
	data, mimeType, err := readCover(r)
	if err != nil {
		return form, err
	}
	form.Playlist.Cover = data
	form.Playlist.CoverMIME = mimeType
	return form, nil
}

func parseJSONForm(body io.Reader) (playlistusecase.ImportInput, error) {
	var input playlistRequest
	if err := decodeJSON(body, &input); err != nil {
		return playlistusecase.ImportInput{}, err
	}
	return playlistusecase.ImportInput{
		Playlist: models.PlaylistInput{
			Name:        input.Name,
			Description: input.Description,
		},
	}, nil
}

func readCover(r *http.Request) ([]byte, string, error) {
	file, _, err := r.FormFile("cover")
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, _coverLimit+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > _coverLimit {
		return nil, "", &http.MaxBytesError{Limit: _coverLimit}
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, "", requestError{message: "Выберите файл JPG или PNG."}
	}
	return data, "image/" + format, nil
}

func decodeJSON(body io.Reader, target easyjson.Unmarshaler) error {
	err := easyjson.UnmarshalFromReader(body, target)
	if err == nil {
		return nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return err
	}
	return requestError{message: models.MsgInvalidJSON}
}

type requestError struct{ message string }

func (e requestError) Error() string { return e.message }

func writeError(ctx context.Context, w http.ResponseWriter, err error) {
	var (
		invalid         requestError
		invalidPlaylist playlistusecase.ValidationError
		tooLarge        *http.MaxBytesError
	)
	switch {
	case errors.Is(err, models.ErrPlaylistNotFound), errors.Is(err, models.ErrTrackNotFound),
		errors.Is(err, models.ErrMediaFileNotFound), errors.Is(err, os.ErrNotExist):
		response.WriteError(ctx, w, http.StatusNotFound, models.CodeNotFound, models.MsgNotFound)
	case errors.Is(err, models.ErrPlaylistImportDeleted):
		response.WriteError(ctx, w, http.StatusGone, "playlist_import_deleted", "Импортированный плейлист удалён.")
	case errors.Is(err, playlistusecase.ErrImportAccountChanged):
		response.WriteError(ctx, w, http.StatusForbidden, models.CodeForbidden, "Сессия аккаунта изменилась. Повторите вход.")
	case errors.As(err, &tooLarge):
		response.WriteError(ctx, w, http.StatusRequestEntityTooLarge, models.CodeValidationFailed,
			"Файл или запрос превышает допустимый размер.",
		)
	case errors.As(err, &invalid):
		response.WriteError(ctx, w, http.StatusBadRequest, models.CodeValidationFailed, invalid.message)
	case errors.As(err, &invalidPlaylist):
		response.WriteError(ctx, w, http.StatusBadRequest, models.CodeValidationFailed, invalidPlaylist.Message)
	default:
		zerolog.Ctx(ctx).Error().Err(err).Str("operation", "playlist.request").Msg("playlist request")
		response.WriteError(ctx, w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
	}
}

//easyjson:json
type listResponse struct {
	Playlists []card `json:"playlists"`
}

//easyjson:json
type importResponse struct {
	Playlist ownerDetail `json:"playlist"`
	Skipped  []string    `json:"skipped_track_ids"`
}

//easyjson:json
type tracksRequest struct {
	IDs []string `json:"track_ids"`
}

//easyjson:json
type playlistRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

//easyjson:json
type trackIDs []string
