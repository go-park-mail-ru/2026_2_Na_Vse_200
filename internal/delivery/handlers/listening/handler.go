package listening

import (
	"context"
	"errors"
	"net/http"

	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/delivery/response"
	listeningusecase "2026_2_Na_Vse_200/internal/usecase/listening"
	"2026_2_Na_Vse_200/pkg/models"
	"github.com/mailru/easyjson"
	"github.com/rs/zerolog"
)

const maxBodySize = 4096

type Usecase interface {
	Record(context.Context, models.UserID, models.ListeningEvent) error
	Profile(context.Context, models.UserID, string) (listeningusecase.Profile, error)
}

type Handler struct {
	listening Usecase
}

func New(usecase Usecase) *Handler {
	return &Handler{listening: usecase}
}

func (h *Handler) Record(w http.ResponseWriter, r *http.Request) {
	session, ok := middleware.SessionFromContext(r.Context())
	if !ok {
		response.WriteError(r.Context(), w, http.StatusUnauthorized, models.CodeUnauthorized, models.MsgUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var request eventRequest
	if err := easyjson.UnmarshalFromReader(r.Body, &request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.WriteError(r.Context(), w, http.StatusRequestEntityTooLarge, models.CodeValidationFailed, "Запрос превышает допустимый размер")
			return
		}
		response.WriteError(r.Context(), w, http.StatusBadRequest, models.CodeInvalidJSON, models.MsgInvalidJSON)
		return
	}
	err := h.listening.Record(r.Context(), session.UserID, models.ListeningEvent{
		ID: models.ListeningEventID(request.PlaybackID), TrackID: models.TrackID(request.TrackID),
		StartedAt: request.StartedAt, ListenedMS: request.ListenedMS,
	})
	if err != nil {
		writeError(r.Context(), w, err, "listening.record")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Profile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, ok := middleware.SessionFromContext(r.Context())
	if !ok {
		response.WriteError(r.Context(), w, http.StatusUnauthorized, models.CodeUnauthorized, models.MsgUnauthorized)
		return
	}
	profile, err := h.listening.Profile(r.Context(), session.UserID, r.URL.Query().Get("timezone"))
	if err != nil {
		writeError(r.Context(), w, err, "listening.profile")
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, newProfileResponse(profile))
}

func writeError(ctx context.Context, w http.ResponseWriter, err error, operation string) {
	var invalid *models.ValidationError
	switch {
	case errors.As(err, &invalid):
		response.WriteFieldsError(ctx, w, http.StatusBadRequest, models.CodeValidationFailed, models.MsgValidationFailed, invalid.Fields)
	case errors.Is(err, models.ErrTrackNotFound):
		response.WriteError(ctx, w, http.StatusNotFound, models.CodeNotFound, models.MsgNotFound)
	case errors.Is(err, models.ErrListeningConflict):
		response.WriteError(ctx, w, http.StatusConflict, "listening_conflict", "Конфликт ID воспроизведения")
	default:
		zerolog.Ctx(ctx).Error().Err(err).Str("operation", operation).Msg("ошибка обработки прослушивания")
		response.WriteError(ctx, w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
	}
}
