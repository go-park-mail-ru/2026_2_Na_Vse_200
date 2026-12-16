package music

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"uuid"

	"2026_2_Na_Vse_200/internal/delivery/handlers/home"
	"2026_2_Na_Vse_200/internal/delivery/response"
	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/internal/usecase/catalog"
	"github.com/rs/zerolog"
)

type SearchUsecase interface {
	Search(context.Context, models.SearchQuery) (catalog.SearchPage, error)
}

type AlbumReader interface {
	Album(context.Context, models.AlbumID) (models.AlbumPage, error)
}

type Handler struct {
	search SearchUsecase
	albums AlbumReader
}

func New(search SearchUsecase, albums AlbumReader) *Handler {
	return &Handler{search: search, albums: albums}
}

func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	page, err := h.search.Search(r.Context(), models.SearchQuery{
		Text:   values.Get("q"),
		Kind:   models.SearchKind(values.Get("type")),
		Limit:  paginationValue(values.Get("limit"), 20),
		Offset: paginationValue(values.Get("offset"), 0),
	})
	switch {
	case errors.Is(err, catalog.ErrInvalidSearchKind):
		response.WriteError(r.Context(), w, http.StatusBadRequest, models.CodeValidationFailed, "Некорректный тип поиска.")
		return
	case errors.Is(err, catalog.ErrInvalidSearchPagination):
		response.WriteError(r.Context(), w, http.StatusBadRequest, "invalid_pagination", "limit: от 1 до 100, offset: не меньше 0")
		return
	case err != nil:
		zerolog.Ctx(r.Context()).Error().Err(err).Str("operation", "catalog.search").Msg("search catalog")
		response.WriteError(r.Context(), w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, searchResponse{
		Tracks:  home.NewTrackResponses(page.Tracks),
		Artists: home.NewArtistResponses(page.Artists),
		Albums:  home.NewAlbumResponses(page.Albums),
		HasMore: map[string]bool{
			"tracks":  page.HasMoreTracks,
			"artists": page.HasMoreArtists,
			"albums":  page.HasMoreAlbums,
		},
	})
}

func paginationValue(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return value
}

func (h *Handler) Album(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		response.WriteError(r.Context(), w, http.StatusNotFound, models.CodeNotFound, models.MsgNotFound)
		return
	}
	page, err := h.albums.Album(r.Context(), models.AlbumID(id.String()))
	switch {
	case errors.Is(err, models.ErrAlbumNotFound):
		response.WriteError(r.Context(), w, http.StatusNotFound, models.CodeNotFound, models.MsgNotFound)
	case err != nil:
		zerolog.Ctx(r.Context()).Error().Err(err).Str("operation", "catalog.album").Msg("read album page")
		response.WriteError(r.Context(), w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
	default:
		response.WriteJSON(r.Context(), w, http.StatusOK, albumPageResponse{AlbumResponse: home.NewAlbumResponse(page.Album), Tracks: home.NewTrackResponses(page.Tracks)})
	}
}

//go:generate go run github.com/mailru/easyjson/easyjson -pkg -output_filename music_easyjson.go .

//easyjson:json
type searchResponse struct {
	Tracks  []home.TrackResponse  `json:"tracks"`
	Artists []home.ArtistResponse `json:"artists"`
	Albums  []home.AlbumResponse  `json:"albums"`
	HasMore map[string]bool       `json:"has_more"`
}

//easyjson:json
type albumPageResponse struct {
	home.AlbumResponse

	Tracks []home.TrackResponse `json:"tracks"`
}
