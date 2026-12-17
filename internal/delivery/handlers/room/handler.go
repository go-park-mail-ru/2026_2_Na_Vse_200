package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
	"uuid"

	"2026_2_Na_Vse_200/internal/delivery/mediaurl"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/delivery/response"
	"2026_2_Na_Vse_200/internal/models"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	"github.com/rs/zerolog"
)

type UseCases interface {
	Current(context.Context, models.UserID) (roommodel.CurrentRoom, error)
	Create(context.Context, models.UserID, string) (string, error)
	Join(context.Context, string, string, models.UserID) error
	Get(context.Context, string, partyroom.Actor) (partyroom.Snapshot, error)
	History(context.Context, string, partyroom.Actor) ([]roommodel.Item, error)
	Playlist(context.Context, string, models.UserID) (partyroom.Playlist, error)
	Add(context.Context, string, partyroom.Actor, string, string) (partyroom.Snapshot, error)
	RemoveOwn(context.Context, string, models.UserID, string) (partyroom.Snapshot, error)
	Control(context.Context, string, models.UserID, partyroom.Control) (partyroom.Snapshot, error)
	Rename(context.Context, string, models.UserID, string) (partyroom.Snapshot, error)
	Close(context.Context, string, models.UserID) error
	Leave(context.Context, string, models.UserID) error
}

type Changes interface {
	Subscribe(string) (<-chan struct{}, func())
}

type Handler struct {
	rooms         UseCases
	changes       Changes
	lifetime      context.Context
	allowedOrigin string
}

func New(ctx context.Context, rooms UseCases, changes Changes, allowedOrigin string) *Handler {
	return &Handler{rooms: rooms, changes: changes, lifetime: ctx, allowedOrigin: allowedOrigin}
}

func (h *Handler) Register(mux *http.ServeMux, auth middleware.Middleware, sessionByID middleware.SessionByIDFunc) {
	register := func(pattern string, handle http.HandlerFunc) {
		mux.Handle(pattern, noStore(auth(handle)))
	}
	registerRoom := func(pattern string, handle func(http.ResponseWriter, *http.Request, string)) {
		register(pattern, func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if canonical, ok := parseUUID(id); !ok || canonical != id {
				respond(w, r, 0, nil, roommodel.ErrGone)
				return
			}
			handle(w, r, id)
		})
	}
	register("GET /api/v1/rooms/current", h.current)
	register("POST /api/v1/rooms", h.create)
	registerRoom("GET /api/v1/rooms/{id}/socket", func(w http.ResponseWriter, r *http.Request, id string) {
		h.socket(w, r, id, sessionByID)
	})
	registerRoom("GET /api/v1/rooms/{id}/playlist", h.playlist)
	registerRoom("GET /api/v1/rooms/{id}/host", h.get(true))
	registerRoom("POST /api/v1/rooms/{id}/join", h.join)
	registerRoom("GET /api/v1/rooms/{id}", h.get(false))
	registerRoom("GET /api/v1/rooms/{id}/history", h.history)
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type currentRoomResponse struct {
	ID   string `json:"id"`
	Role string `json:"role,omitempty"`
}

type playlistResponse struct {
	Title    string   `json:"title"`
	TrackIDs []string `json:"track_ids"`
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) {
	room, err := h.rooms.Current(r.Context(), accountID(r))
	respond(w, r, http.StatusOK, currentRoomResponse{ID: room.ID, Role: room.Role}, err)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var body struct{ Title string }
	if !decode(w, r, &body) {
		return
	}
	id, err := h.rooms.Create(r.Context(), accountID(r), body.Title)
	if errors.Is(err, partyroom.ErrTitle) {
		invalid(w, r, "Введите название от 1 до 60 символов без переносов строк.")
		return
	}
	respond(w, r, http.StatusOK, map[string]string{"id": id}, err)
}

func (h *Handler) playlist(w http.ResponseWriter, r *http.Request, id string) {
	playlist, err := h.rooms.Playlist(r.Context(), id, accountID(r))
	respond(w, r, http.StatusOK, playlistResponse{Title: playlist.Title, TrackIDs: playlist.TrackIDs}, err)
}

func (h *Handler) join(w http.ResponseWriter, r *http.Request, id string) {
	var body struct{ Invite string }
	if !decode(w, r, &body) {
		return
	}
	invite, ok := parseUUID(body.Invite)
	if !ok {
		respond(w, r, 0, nil, partyroom.ErrInvite)
		return
	}
	if err := h.rooms.Join(r.Context(), id, invite, accountID(r)); err != nil {
		respond(w, r, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) get(host bool) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, id string) {
		actor := partyroom.Actor{Account: accountID(r), Host: host}
		state, err := h.rooms.Get(r.Context(), id, actor)
		respond(w, r, http.StatusOK, mapSnapshot(state), err)
	}
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request, id string) {
	items, err := h.rooms.History(r.Context(), id, partyroom.Actor{Account: accountID(r)})
	respond(w, r, http.StatusOK, mapItems(items), err)
}

type trackResponse struct {
	ID         models.TrackID `json:"id"`
	Title      string         `json:"title"`
	Artists    []string       `json:"artists"`
	Cover      *string        `json:"cover_url"`
	DurationMS int            `json:"duration_ms"`
}

type itemResponse struct {
	ID        string        `json:"id"`
	AddedBy   string        `json:"added_by"`
	CanRemove bool          `json:"can_remove"`
	Track     trackResponse `json:"track"`
}

type snapshotResponse struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	ExpiresAt   time.Time      `json:"expires_at"`
	Revision    int64          `json:"revision"`
	Invite      string         `json:"invite,omitempty"`
	GuestCount  int            `json:"guest_count"`
	Playing     bool           `json:"playing"`
	PositionMS  int64          `json:"position_ms"`
	HostOnline  bool           `json:"host_online"`
	HasLease    bool           `json:"has_lease"`
	HasTracks   bool           `json:"has_tracks"`
	HasPrevious bool           `json:"has_previous"`
	Current     *itemResponse  `json:"current"`
	Queue       []itemResponse `json:"queue"`
}

func mapItem(item roommodel.Item) itemResponse {
	artists := make([]string, 0, len(item.Track.Artists))
	for _, artist := range item.Track.Artists {
		artists = append(artists, artist.Name)
	}
	return itemResponse{
		ID:        item.ID,
		AddedBy:   item.AddedBy,
		CanRemove: item.CanRemove,
		Track: trackResponse{
			ID:         item.Track.ID,
			Title:      item.Track.Title,
			Artists:    artists,
			Cover:      mediaurl.OptionalPath(item.Track.CoverFileID),
			DurationMS: item.Track.DurationMS,
		},
	}
}

func mapSnapshot(snapshot partyroom.Snapshot) snapshotResponse {
	out := snapshotResponse{
		ID:          snapshot.Status.ID,
		Title:       snapshot.Status.Title,
		Invite:      snapshot.Invite,
		ExpiresAt:   snapshot.Status.ExpiresAt,
		Revision:    snapshot.Status.Revision,
		GuestCount:  snapshot.GuestCount,
		Playing:     snapshot.Status.Playing,
		PositionMS:  snapshot.Status.PositionMS,
		HostOnline:  snapshot.Status.HostOnline,
		HasLease:    snapshot.HasLease,
		HasTracks:   snapshot.HasTracks,
		HasPrevious: snapshot.HasPrevious,
		Queue:       mapItems(snapshot.Queue),
	}
	if snapshot.Current != nil {
		item := mapItem(*snapshot.Current)
		out.Current = &item
	}
	return out
}

func mapItems(items []roommodel.Item) []itemResponse {
	out := make([]itemResponse, 0, len(items))
	for _, item := range items {
		out = append(out, mapItem(item))
	}
	return out
}

func decode(w http.ResponseWriter, r *http.Request, body any) bool {
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	reader.DisallowUnknownFields()
	if err := reader.Decode(body); err != nil || reader.Decode(new(any)) != io.EOF {
		invalid(w, r, "Некорректный запрос комнаты.")
		return false
	}
	return true
}

func parseUUID(value string) (string, bool) {
	id, err := uuid.Parse(value)
	return id.String(), err == nil
}

func accountID(r *http.Request) models.UserID {
	session, _ := middleware.SessionFromContext(r.Context())
	return session.UserID
}

func invalid(w http.ResponseWriter, r *http.Request, message string) {
	response.WriteError(r.Context(), w, http.StatusBadRequest, models.CodeValidationFailed, message)
}

type problem struct {
	err     error
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

var _roomProblems = []problem{
	{err: errInvalidSocketCommand, Status: 400, Code: models.CodeValidationFailed, Message: "Некорректная команда комнаты."},
	{err: errSocketForbidden, Status: 403, Code: "action_forbidden", Message: "У вас нет прав на это действие."},
	{err: models.ErrSessionExpired, Status: 401, Code: models.CodeUnauthorized, Message: models.MsgUnauthorized},
	{err: models.ErrSessionNotFound, Status: 401, Code: models.CodeUnauthorized, Message: models.MsgUnauthorized},
	{err: partyroom.ErrClosed, Status: 410, Code: "room_closed", Message: "Комната уже закрыта."},
	{err: roommodel.ErrGone, Status: 404, Code: "room_not_found", Message: "Проверьте ссылку-приглашение."},
	{err: partyroom.ErrFull, Status: 409, Code: "room_full", Message: "В комнате уже 150 гостей."},
	{err: roommodel.ErrMember, Status: 403, Code: "room_not_joined", Message: "Откройте ссылку-приглашение, чтобы войти."},
	{err: partyroom.ErrInvite, Status: 403, Code: "invalid_invite", Message: "Ссылка-приглашение недействительна."},
	{err: partyroom.ErrBusy, Status: 409, Code: "room_player_busy", Message: "Звук комнаты уже воспроизводится в другой вкладке или на другом устройстве."},
	{err: partyroom.ErrStale, Status: 409, Code: "room_track_changed", Message: "Трек уже сменился. Очередь обновится."},
	{err: partyroom.ErrEmpty, Status: 409, Code: "room_queue_empty", Message: "Добавьте трек в очередь."},
	{err: partyroom.ErrNoPrevious, Status: 409, Code: "room_history_empty", Message: "В истории комнаты пока нет треков."},
	{err: partyroom.ErrOrder, Status: 409, Code: "room_queue_changed", Message: "Очередь уже изменилась. Попробуйте ещё раз."},
	{err: roommodel.ErrItem, Status: 409, Code: "room_item_unavailable", Message: "Этот трек уже убран или воспроизводится."},
	{err: partyroom.ErrLimit, Status: 409, Code: "room_limit", Message: "Достигнут лимит треков комнаты."},
	{err: roommodel.ErrCooldown, Status: 429, Code: "room_cooldown", Message: "Подождите немного перед добавлением следующего трека."},
	{err: models.ErrTrackNotFound, Status: 404, Code: "track_unavailable", Message: "Этот трек больше недоступен."},
}

func roomProblem(ctx context.Context, err error) problem {
	for _, entry := range _roomProblems {
		if errors.Is(err, entry.err) {
			return entry
		}
	}
	zerolog.Ctx(ctx).Error().Err(err).Str("operation", "partyroom").Msg("room request")
	return problem{err: err, Status: http.StatusInternalServerError, Code: models.CodeInternal, Message: models.MsgInternal}
}

func respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err == nil {
		response.WriteJSON(r.Context(), w, status, body)
		return
	}
	problem := roomProblem(r.Context(), err)
	response.WriteError(r.Context(), w, problem.Status, problem.Code, problem.Message)
}
