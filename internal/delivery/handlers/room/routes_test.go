package room

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"2026_2_Na_Vse_200/internal/delivery/middleware"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	"2026_2_Na_Vse_200/pkg/models"
	"golang.org/x/net/websocket"
)

const testRoomID = "abcdef00-0000-4000-8000-000000000001"
const testInvite = "abcdef00-0000-4000-8000-000000000002"
const roomsPath = "/api/v1/rooms"
const roomPath = roomsPath + "/" + testRoomID

type routeRooms struct {
	UseCases
	closed atomic.Bool
}

func (u *routeRooms) Current(_ context.Context, account models.UserID) (roommodel.CurrentRoom, error) {
	return roommodel.CurrentRoom{ID: testRoomID, Role: string(account)}, nil
}

func (u *routeRooms) Create(_ context.Context, _ models.UserID, title string) (string, error) {
	if title == "" {
		return "", partyroom.ErrTitle
	}
	return testRoomID, nil
}

func (u *routeRooms) Join(_ context.Context, id, invite string, account models.UserID) error {
	if id != testRoomID || invite != testInvite || account != "guest" {
		return partyroom.ErrInvite
	}
	return nil
}

func (u *routeRooms) Get(_ context.Context, id string, actor partyroom.Actor) (partyroom.Snapshot, error) {
	if u.closed.Load() {
		return partyroom.Snapshot{}, partyroom.ErrClosed
	}
	if id != testRoomID || (actor.Host && actor.Account != "host") {
		return partyroom.Snapshot{}, roommodel.ErrGone
	}
	item := roommodel.Item{ID: "entry", Track: models.Track{ID: "track", Title: "Song",
		Artists: []models.ArtistRef{{Name: "Artist"}}}}
	state := partyroom.Snapshot{Status: roommodel.RoomStatus{
		ID: id, Title: "Listening room", ExpiresAt: time.Now().Add(time.Hour), Revision: 7,
	}, Current: &item, Queue: []roommodel.Item{item}}
	if actor.Host {
		state.Invite = testInvite
	}
	return state, nil
}

func (u *routeRooms) History(context.Context, string, partyroom.Actor) ([]roommodel.Item, error) {
	return []roommodel.Item{{ID: "played"}}, nil
}

func (u *routeRooms) Playlist(context.Context, string, models.UserID) (partyroom.Playlist, error) {
	return partyroom.Playlist{Title: "Listening room", TrackIDs: []string{"track"}}, nil
}

func (u *routeRooms) Add(ctx context.Context, id string, actor partyroom.Actor, item, track string) (partyroom.Snapshot, error) {
	state, err := u.Get(ctx, id, actor)
	state.Queue = []roommodel.Item{{ID: item, Track: models.Track{ID: models.TrackID(track)}}}
	return state, err
}

func (u *routeRooms) Rename(ctx context.Context, id string, owner models.UserID, title string) (partyroom.Snapshot, error) {
	if title == "" {
		return partyroom.Snapshot{}, partyroom.ErrTitle
	}
	state, err := u.Get(ctx, id, partyroom.Actor{Account: owner, Host: true})
	state.Status.Title = title
	return state, err
}

func (u *routeRooms) RemoveOwn(ctx context.Context, id string, guest models.UserID, _ string) (partyroom.Snapshot, error) {
	state, err := u.Get(ctx, id, partyroom.Actor{Account: guest})
	state.Queue = nil
	return state, err
}

func (u *routeRooms) Close(context.Context, string, models.UserID) error {
	u.closed.Store(true)
	return nil
}

type routeChanges chan struct{}

func (c routeChanges) Subscribe(string) (<-chan struct{}, func()) { return c, func() {} }

func routeSession(_ context.Context, id models.SessionID) (models.Session, error) {
	return models.Session{ID: id, UserID: models.UserID(id), ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func TestRoomHTTPRoutes(t *testing.T) {
	mux := http.NewServeMux()
	New(t.Context(), &routeRooms{}, nil, "").Register(mux, middleware.WithAuth("session", routeSession), routeSession)
	for _, tt := range []struct {
		name, method, path, account, body, want string
		status                                  int
		origin                                  string
	}{
		{"current", "GET", roomsPath + "/current", "host", "", `"role":"host"`, 200, ""},
		{"create", "POST", roomsPath, "host", `{"title":"Room"}`, testRoomID, 200, ""},
		{"unknown field", "POST", roomsPath, "host", `{"extra":true}`, models.CodeValidationFailed, 400, ""},
		{"invalid title", "POST", roomsPath, "host", `{"title":""}`, models.CodeValidationFailed, 400, ""},
		{"join", "POST", roomPath + "/join", "guest", `{"invite":"` + strings.ToUpper(testInvite) + `"}`, "", 204, ""},
		{"malformed invite", "POST", roomPath + "/join", "guest", `{}`, "invalid_invite", 403, ""},
		{"wrong invite", "POST", roomPath + "/join", "guest", `{"invite":"` + testRoomID + `"}`, "invalid_invite", 403, ""},
		{"playlist", "GET", roomPath + "/playlist", "guest", "", `"track_ids":["track"]`, 200, ""},
		{"host snapshot", "GET", roomPath + "/host", "host", "", testInvite, 200, ""},
		{"guest snapshot", "GET", roomPath, "guest", "", `"artists":["Artist"]`, 200, ""},
		{"guest denied host snapshot", "GET", roomPath + "/host", "guest", "", "room_not_found", 404, ""},
		{"history", "GET", roomPath + "/history", "host", "", `"id":"played"`, 200, ""},
		{"noncanonical ID", "GET", roomsPath + "/" + strings.ToUpper(testRoomID), "host", "", "room_not_found", 404, ""},
		{"missing upgrade", "GET", roomPath + "/socket", "guest", "", models.CodeValidationFailed, 400, ""},
		{"foreign origin", "GET", roomPath + "/socket", "guest", "", "invalid_origin", 403, "https://foreign.example"},
		{"missing role", "GET", roomPath + "/socket", "guest", "", models.CodeValidationFailed, 400, "http://example.com"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.AddCookie(&http.Cookie{Name: "session", Value: tt.account})
			if tt.origin != "" {
				req.Header.Set("Upgrade", "websocket")
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.want) || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status = %d, headers = %v, body = %s", rec.Code, rec.Header(), rec.Body)
			}
			if tt.path == roomPath && strings.Contains(rec.Body.String(), "invite") {
				t.Fatalf("guest snapshot leaked the invitation: %s", rec.Body)
			}
		})
	}
}

func TestRoomSocketCommandsAndNotifications(t *testing.T) {
	rooms := &routeRooms{}
	changes := make(routeChanges, 1)
	var expired atomic.Bool
	sessions := func(ctx context.Context, id models.SessionID) (models.Session, error) {
		if expired.Load() {
			return models.Session{}, models.ErrSessionExpired
		}
		return routeSession(ctx, id)
	}
	mux := http.NewServeMux()
	New(t.Context(), rooms, changes, "").Register(mux, middleware.WithAuth("session", sessions), sessions)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	receive := func(conn *websocket.Conn) socketMessage {
		t.Helper()
		var message socketMessage
		if err := websocket.JSON.Receive(conn, &message); err != nil {
			t.Fatal(err)
		}
		return message
	}
	connect := func(role string) *websocket.Conn {
		t.Helper()
		addr := "ws" + strings.TrimPrefix(server.URL, "http") + roomPath + "/socket?role=" + role
		cfg, err := websocket.NewConfig(addr, server.URL)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Header.Set("Cookie", "session="+role)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		conn, err := cfg.DialContext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if initial := receive(conn); initial.Room == nil || initial.Room.ID != testRoomID {
			t.Fatalf("missing initial room: %+v", initial)
		}
		return conn
	}
	send := func(conn *websocket.Conn, command socketCommand) socketMessage {
		t.Helper()
		if err := websocket.JSON.Send(conn, command); err != nil {
			t.Fatal(err)
		}
		return receive(conn)
	}
	guest := connect("guest")
	changes <- struct{}{}
	if update := receive(guest); update.RequestID != 0 || update.Room == nil || update.Room.Revision != 7 {
		t.Fatalf("room notification = %+v", update)
	}
	if ping := send(guest, socketCommand{RequestID: 1, Action: "ping"}); ping.RequestID != 1 || ping.Error != nil || ping.Room != nil {
		t.Fatalf("ping reply = %+v", ping)
	}
	if forbidden := send(guest, socketCommand{RequestID: 2, Action: "rename"}); forbidden.Error == nil || forbidden.Error.Status != 403 {
		t.Fatalf("guest rename = %+v", forbidden)
	}
	if bad := send(guest, socketCommand{RequestID: 3, Action: "add"}); bad.Error == nil || bad.Error.Status != 400 {
		t.Fatalf("invalid add = %+v", bad)
	}
	if added := send(guest, socketCommand{RequestID: 4, Action: "add", Track: testRoomID, Item: testInvite}); added.Room == nil ||
		len(added.Room.Queue) != 1 || added.Room.Queue[0].ID != testInvite || added.Room.Queue[0].Track.ID != testRoomID {
		t.Fatalf("add reply = %+v", added)
	}
	if removed := send(guest, socketCommand{RequestID: 5, Action: "remove", Item: testInvite}); removed.Room == nil || len(removed.Room.Queue) != 0 {
		t.Fatalf("remove reply = %+v", removed)
	}

	host := connect("host")
	if invalid := send(host, socketCommand{RequestID: 1, Action: "rename"}); invalid.Error == nil || invalid.Error.Status != 400 {
		t.Fatalf("empty rename = %+v", invalid)
	}
	if renamed := send(host, socketCommand{RequestID: 2, Action: "rename", Title: "New title"}); renamed.Room == nil || renamed.Room.Title != "New title" {
		t.Fatalf("rename reply = %+v", renamed)
	}
	if invalid := send(host, socketCommand{RequestID: 3, Action: "control", Control: socketControl{Action: "unknown"}}); invalid.Error == nil || invalid.Error.Status != 400 {
		t.Fatalf("invalid control = %+v", invalid)
	}
	expired.Store(true)
	if logout := send(guest, socketCommand{RequestID: 6, Action: "ping"}); logout.Error == nil || logout.Error.Status != 401 {
		t.Fatalf("expired session reply = %+v", logout)
	}
	expired.Store(false)
	if closed := send(host, socketCommand{RequestID: 4, Action: "close"}); closed.RequestID != 4 || closed.Error != nil || !rooms.closed.Load() {
		t.Fatalf("close reply = %+v", closed)
	}
}
