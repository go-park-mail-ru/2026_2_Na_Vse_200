package room

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/delivery/response"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	"golang.org/x/net/websocket"
)

var (
	errInvalidSocketCommand = errors.New("invalid room command")
	errSocketForbidden      = errors.New("room command forbidden")
)

type socketCommand struct {
	RequestID int           `json:"request_id"`
	Action    string        `json:"action"`
	Control   socketControl `json:"control"`
	Title     string        `json:"title"`
	Track     string        `json:"track"`
	Item      string        `json:"item"`
}

type socketControl struct {
	Action     string   `json:"Action"`
	Lease      string   `json:"Lease"`
	Expected   string   `json:"Expected"`
	Item       string   `json:"Item"`
	Playing    bool     `json:"Playing"`
	PositionMS *int32   `json:"PositionMS"`
	Order      []string `json:"Order"`
	Revision   int64    `json:"Revision"`
}

type socketMessage struct {
	RequestID int               `json:"request_id,omitempty"`
	Room      *snapshotResponse `json:"room,omitempty"`
	Error     *problem          `json:"error,omitempty"`
}

func (h *Handler) socket(w http.ResponseWriter, r *http.Request, id string, sessionByID middleware.SessionByIDFunc) {
	if r.ProtoMajor != 1 || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		invalid(w, r, "Ожидается WebSocket-подключение.")
		return
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") ||
		origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" ||
		(!strings.EqualFold(origin.Host, r.Host) && !strings.EqualFold(origin.String(), h.allowedOrigin)) {
		response.WriteError(r.Context(), w, http.StatusForbidden, "invalid_origin", "Подключение с этого сайта запрещено.")
		return
	}
	session, _ := middleware.SessionFromContext(r.Context())
	role := r.URL.Query().Get("role")
	if role != "host" && role != "guest" {
		invalid(w, r, "Укажите роль в комнате.")
		return
	}
	actor := partyroom.Actor{Account: session.UserID, Host: role == "host"}

	websocket.Handler(func(conn *websocket.Conn) {
		h.serveRoomSocket(conn, id, actor, session, sessionByID)
	}).ServeHTTP(w, r)
}

func (h *Handler) serveRoomSocket(conn *websocket.Conn, id string, actor partyroom.Actor,
	session models.Session, sessionByID middleware.SessionByIDFunc,
) {
	ctx, cancel := context.WithCancel(conn.Request().Context())
	defer cancel()
	stop := context.AfterFunc(h.lifetime, cancel)
	defer stop()
	conn.MaxPayloadBytes = 8192
	changes, unsubscribe := h.changes.Subscribe(id)
	defer unsubscribe()

	send := func(requestID int, room *snapshotResponse, err error) bool {
		message := socketMessage{RequestID: requestID, Room: room}
		if err != nil {
			problem := roomProblem(ctx, err)
			message.Error = &problem
		}
		_ = conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
		return websocket.JSON.Send(conn, message) == nil
	}

	var lastRoom partyroom.Snapshot
	snapshot := func() bool {
		query, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		room, err := h.rooms.Get(query, id, actor)
		if err != nil {
			send(0, nil, err)
			return false
		}
		lastRoom = room
		state := mapSnapshot(room)
		return send(0, &state, nil)
	}
	if !snapshot() {
		return
	}

	commands := make(chan socketCommand)
	go func() {
		defer close(commands)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
			var command socketCommand
			if err := websocket.JSON.Receive(conn, &command); err != nil || command.RequestID < 1 {
				return
			}
			select {
			case commands <- command:
			case <-ctx.Done():
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			if session.IsExpired(time.Now()) {
				send(0, nil, models.ErrSessionExpired)
				return
			}
			if !snapshot() {
				return
			}
		case command, open := <-commands:
			if !open {
				return
			}
			query, finish := context.WithTimeout(ctx, 5*time.Second)
			current, err := sessionByID(query, session.ID)
			if err != nil {
				finish()
				send(0, nil, err)
				return
			}
			session = current
			var state *snapshotResponse
			if command.Action == "ping" {
				finish()
				now := time.Now()
				if (!now.Before(lastRoom.Status.ExpiresAt) || (lastRoom.Status.HostOnline && !now.Before(lastRoom.Status.LeaseUntil))) && !snapshot() {
					return
				}
			} else {
				state, err = h.socketAction(query, id, actor, command)
				finish()
			}
			if !send(command.RequestID, state, err) ||
				(err == nil && (command.Action == "close" || command.Action == "leave")) {
				return
			}
		}
	}
}

func validControl(body *socketControl) bool {
	var ok bool
	switch body.Action {
	case "heartbeat", "playback", "next", "previous":
		body.Lease, ok = parseUUID(body.Lease)
	case "remove":
		body.Item, ok = parseUUID(body.Item)
	case "reorder":
		ok = body.Revision > 0 && len(body.Order) >= 2 && len(body.Order) <= partyroom.MaxQueuedTracks
		for i, item := range body.Order {
			var valid bool
			body.Order[i], valid = parseUUID(item)
			ok = ok && valid
		}
	default:
		ok = false
	}
	if ok && body.Expected != "" {
		body.Expected, ok = parseUUID(body.Expected)
	}
	return ok && (body.PositionMS == nil || *body.PositionMS >= 0)
}

func (h *Handler) socketAction(ctx context.Context, id string, actor partyroom.Actor, command socketCommand) (*snapshotResponse, error) {
	switch command.Action {
	case "control", "rename", "close":
		if !actor.Host || actor.Account == "" {
			return nil, errSocketForbidden
		}
	case "remove", "leave":
		if actor.Host || actor.Account == "" {
			return nil, errSocketForbidden
		}
	}
	var state partyroom.Snapshot
	var err error
	switch command.Action {
	case "add":
		item, itemOK := parseUUID(command.Item)
		track, trackOK := parseUUID(command.Track)
		if !itemOK || !trackOK {
			return nil, errInvalidSocketCommand
		}
		state, err = h.rooms.Add(ctx, id, actor, item, track)
	case "remove":
		item, ok := parseUUID(command.Item)
		if !ok {
			return nil, errInvalidSocketCommand
		}
		state, err = h.rooms.RemoveOwn(ctx, id, actor.Account, item)
	case "control":
		if !validControl(&command.Control) {
			return nil, errInvalidSocketCommand
		}
		input := command.Control
		state, err = h.rooms.Control(ctx, id, actor.Account, partyroom.Control{
			Action:     input.Action,
			Lease:      input.Lease,
			Expected:   input.Expected,
			Item:       input.Item,
			Playing:    input.Playing,
			PositionMS: input.PositionMS,
			Order:      input.Order,
			Revision:   input.Revision,
		})
	case "rename":
		state, err = h.rooms.Rename(ctx, id, actor.Account, command.Title)
	case "close":
		return nil, h.rooms.Close(ctx, id, actor.Account)
	case "leave":
		return nil, h.rooms.Leave(ctx, id, actor.Account)
	default:
		return nil, errInvalidSocketCommand
	}
	if errors.Is(err, partyroom.ErrTitle) {
		err = errInvalidSocketCommand
	}
	if err != nil {
		return nil, err
	}
	result := mapSnapshot(state)
	return &result, nil
}
