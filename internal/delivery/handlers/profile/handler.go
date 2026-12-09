package profile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"uuid"

	"github.com/rs/zerolog"

	"2026_2_Na_Vse_200/internal/delivery/response"
	"2026_2_Na_Vse_200/internal/models"
	profileusecase "2026_2_Na_Vse_200/internal/usecase/profile"
	"2026_2_Na_Vse_200/internal/validation"
)

const (
	maxBodySize   = 1_048_576
	maxAvatarForm = profileusecase.MaxAvatarBytes + 1_048_576
	avatarField   = "avatar"
)

type ProfileService interface {
	Get(ctx context.Context, sessionID models.SessionID, requestedID models.UserID) (models.User, error)
	Update(ctx context.Context, sessionID models.SessionID, requestedID models.UserID, in profileusecase.ProfileUpdateInput) (models.User, error)
	UploadAvatar(ctx context.Context, sessionID models.SessionID, requestedID models.UserID, image []byte) (models.User, error)
}

type ProfileHandler struct {
	profiles   ProfileService
	cookieName string
}

func NewProfileHandler(profiles ProfileService, cookieName string) *ProfileHandler {
	return &ProfileHandler{profiles: profiles, cookieName: cookieName}
}

func (h *ProfileHandler) sessionID(w http.ResponseWriter, r *http.Request) (models.SessionID, bool) {
	cookie, err := r.Cookie(h.cookieName)
	if err != nil || cookie.Value == "" {
		response.WriteError(r.Context(), w, http.StatusUnauthorized, models.CodeUnauthorized, models.MsgUnauthorized)
		return "", false
	}
	return models.SessionID(cookie.Value), true
}

func (h *ProfileHandler) Get(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := h.sessionID(w, r)
	if !ok {
		return
	}
	requestedID, ok := parseUserID(w, r)
	if !ok {
		return
	}
	user, err := h.profiles.Get(r.Context(), sessionID, requestedID)
	if !writeProfileError(r.Context(), w, err, "чтение профиля") {
		return
	}
	body, err := newProfileResponse(user)
	if err != nil {
		zerolog.Ctx(r.Context()).Error().Err(err).Str("operation", "profile.response").Msg("сборка ответа профиля")
		response.WriteError(r.Context(), w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, body)
}

func (h *ProfileHandler) Update(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := h.sessionID(w, r)
	if !ok {
		return
	}
	requestedID, ok := parseUserID(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req updateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.WriteError(r.Context(), w, http.StatusBadRequest, models.CodeInvalidJSON, models.MsgInvalidJSON)
		return
	}

	form := validation.ProfileUpdate(validation.ProfileUpdateInput{
		Email:       req.Email,
		DisplayName: req.DisplayName,
	})
	if len(form.Fields) > 0 {
		response.WriteFieldsError(r.Context(), w, http.StatusBadRequest, models.CodeValidationFailed, models.MsgValidationFailed, form.Fields)
		return
	}
	user, err := h.profiles.Update(r.Context(), sessionID, requestedID, profileusecase.ProfileUpdateInput{
		Email:       form.Email,
		DisplayName: form.DisplayName,
	})
	if !writeProfileError(r.Context(), w, err, "обновление профиля") {
		return
	}
	body, err := newProfileResponse(user)
	if err != nil {
		zerolog.Ctx(r.Context()).Error().Err(err).Str("operation", "profile.response").Msg("сборка ответа профиля")
		response.WriteError(r.Context(), w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, body)
}

func (h *ProfileHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := h.sessionID(w, r)
	if !ok {
		return
	}
	requestedID, ok := parseUserID(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarForm)
	if err := r.ParseMultipartForm(maxAvatarForm); err != nil {
		response.WriteError(r.Context(), w, http.StatusBadRequest, models.CodeInvalidJSON, models.MsgInvalidJSON)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, _, err := r.FormFile(avatarField)
	if err != nil {
		response.WriteFieldsError(r.Context(), w, http.StatusBadRequest, models.CodeValidationFailed, models.MsgValidationFailed, map[string]string{
			avatarField: "Добавьте файл аватара",
		})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, profileusecase.MaxAvatarBytes+1))
	if err != nil {
		response.WriteError(r.Context(), w, http.StatusBadRequest, models.CodeInvalidJSON, models.MsgInvalidJSON)
		return
	}
	if len(data) == 0 || int64(len(data)) > profileusecase.MaxAvatarBytes {
		response.WriteFieldsError(r.Context(), w, http.StatusBadRequest, models.CodeValidationFailed, models.MsgValidationFailed, map[string]string{
			avatarField: "Нужен JPEG, PNG или WebP до 2 МБ",
		})
		return
	}
	user, err := h.profiles.UploadAvatar(r.Context(), sessionID, requestedID, data)
	if !writeProfileError(r.Context(), w, err, "загрузка аватара") {
		return
	}
	body, err := newProfileResponse(user)
	if err != nil {
		zerolog.Ctx(r.Context()).Error().Err(err).Str("operation", "profile.response").Msg("сборка ответа профиля")
		response.WriteError(r.Context(), w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
		return
	}
	response.WriteJSON(r.Context(), w, http.StatusOK, body)
}

type updateRequest struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
}

func parseUserID(w http.ResponseWriter, r *http.Request) (models.UserID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		response.WriteError(r.Context(), w, http.StatusNotFound, models.CodeNotFound, models.MsgNotFound)
		return "", false
	}
	return models.UserID(id.String()), true
}

func writeProfileError(ctx context.Context, w http.ResponseWriter, err error, cause string) bool {
	if err == nil {
		return true
	}
	var validationErr *models.ValidationError
	switch {
	case errors.As(err, &validationErr):
		response.WriteFieldsError(ctx, w, http.StatusBadRequest, models.CodeValidationFailed, models.MsgValidationFailed, validationErr.Fields)
	case errors.Is(err, models.ErrDependencyUnavailable):
		response.WriteError(ctx, w, http.StatusServiceUnavailable, models.CodeInternal, models.MsgInternal)
	case errors.Is(err, models.ErrDependencyTimeout):
		response.WriteError(ctx, w, http.StatusGatewayTimeout, models.CodeInternal, models.MsgInternal)
	case errors.Is(err, models.ErrForbidden):
		response.WriteError(ctx, w, http.StatusForbidden, models.CodeForbidden, models.MsgForbidden)
	case errors.Is(err, models.ErrUnauthorized), errors.Is(err, models.ErrSessionNotFound), errors.Is(err, models.ErrSessionExpired):
		response.WriteError(ctx, w, http.StatusUnauthorized, models.CodeUnauthorized, models.MsgUnauthorized)
	case errors.Is(err, models.ErrEmailTaken):
		response.WriteError(ctx, w, http.StatusConflict, models.CodeEmailTaken, models.MsgEmailTaken)
	case errors.Is(err, models.ErrInvalidAvatar):
		response.WriteFieldsError(ctx, w, http.StatusBadRequest, models.CodeValidationFailed, models.MsgValidationFailed, map[string]string{
			avatarField: "Нужен JPEG, PNG или WebP до 2 МБ",
		})
	default:
		zerolog.Ctx(ctx).Error().Err(err).Str("operation", "profile").Msg(cause)
		response.WriteError(ctx, w, http.StatusInternalServerError, models.CodeInternal, models.MsgInternal)
	}
	return false
}
