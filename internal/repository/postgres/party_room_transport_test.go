package postgres_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"2026_2_Na_Vse_200/internal/delivery/handlers/room"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/repository/postgres"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	"golang.org/x/net/websocket"
)

func TestPartyRoomHTTPAndSocket(t *testing.T) {
	pool, _ := sessionTestDatabase(t)
	ctx := t.Context()
	host := sessionTestUser(t, pool)
	guest := sessionTestUser(t, pool)
	rooms := partyroom.New(postgres.NewPartyRoomRepo(pool))
	roomID, err := rooms.Create(ctx, host.ID, "Вечер")
	if err != nil {
		t.Fatal(err)
	}
	initial, err := rooms.Get(ctx, roomID, partyroom.Actor{Account: host.ID, Host: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := rooms.Join(ctx, roomID, initial.Invite, guest.ID); err != nil {
		t.Fatal(err)
	}

	changes := postgres.NewPartyRoomChanges(pool)
	ready, unsubscribe := changes.Subscribe(roomID)
	defer unsubscribe()
	watchCtx, stopWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		changes.Watch(watchCtx)
	}()
	t.Cleanup(func() {
		stopWatch()
		<-watchDone
	})
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("PostgreSQL room listener did not start")
	}

	sessionByID := func(_ context.Context, id models.SessionID) (models.Session, error) {
		users := map[models.SessionID]models.UserID{"host": host.ID, "guest": guest.ID}
		account, ok := users[id]
		if !ok {
			return models.Session{}, models.ErrSessionNotFound
		}
		return models.Session{ID: id, UserID: account, ExpiresAt: time.Now().Add(time.Hour)}, nil
	}
	mux := http.NewServeMux()
	room.New(ctx, rooms, changes, "").Register(mux, middleware.WithAuth("session", sessionByID), sessionByID)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	assertHTTP := func(path, role string, status int, check func([]byte)) {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.AddCookie(&http.Cookie{Name: "session", Value: role})
		result, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer result.Body.Close()
		body, err := io.ReadAll(result.Body)
		if err != nil || result.StatusCode != status || result.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s as %s: %d %q, %v", path, role, result.StatusCode, body, err)
		}
		check(body)
	}
	base := "/api/v1/rooms/"
	assertHTTP(base+roomID+"/host", "host", http.StatusOK, func(body []byte) {
		var data map[string]json.RawMessage
		if err := json.Unmarshal(body, &data); err != nil || string(data["invite"]) != "\""+initial.Invite+"\"" {
			t.Fatalf("host snapshot: %s (%v)", body, err)
		}
	})
	assertHTTP(base+roomID, "guest", http.StatusOK, func(body []byte) {
		var data map[string]json.RawMessage
		if err := json.Unmarshal(body, &data); err != nil || data["invite"] != nil || string(data["queue"]) != "[]" || string(data["current"]) != "null" {
			t.Fatalf("guest snapshot: %s (%v)", body, err)
		}
	})
	notFound := func(body []byte) {
		if !strings.Contains(string(body), "\"code\":\"room_not_found\"") {
			t.Fatalf("room not found response: %s", body)
		}
	}
	assertHTTP(base+roomID+"/host", "guest", http.StatusNotFound, notFound)
	assertHTTP(base+"ABCDEF00-0000-0000-0000-000000000000/history", "guest", http.StatusNotFound, notFound)

	type message struct {
		RequestID int `json:"request_id"`
		Room      *struct {
			Title    string `json:"title"`
			Revision int64  `json:"revision"`
		} `json:"room"`
		Error *struct {
			Status int    `json:"status"`
			Code   string `json:"code"`
		} `json:"error"`
	}
	receive := func(conn *websocket.Conn) message {
		t.Helper()
		if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var reply message
		if err := websocket.JSON.Receive(conn, &reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	connect := func(role string) (*websocket.Conn, message) {
		t.Helper()
		url := "ws" + strings.TrimPrefix(server.URL, "http") + base + roomID + "/socket?role=" + role
		config, err := websocket.NewConfig(url, server.URL)
		if err != nil {
			t.Fatal(err)
		}
		config.Header.Set("Cookie", "session="+role)
		conn, err := websocket.DialConfig(config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		initial := receive(conn)
		if initial.Room == nil || initial.Room.Title != "Вечер" {
			t.Fatalf("initial socket message: %+v", initial)
		}
		return conn, initial
	}
	assertSocketError := func(conn *websocket.Conn, command string, status int, code string) {
		t.Helper()
		if err := websocket.JSON.Send(conn, map[string]any{"request_id": 1, "action": command}); err != nil {
			t.Fatal(err)
		}
		reply := receive(conn)
		if reply.RequestID != 1 || reply.Error == nil || reply.Error.Status != status || reply.Error.Code != code {
			t.Fatalf("socket command %s: %+v", command, reply)
		}
	}
	hostSocket, _ := connect("host")
	assertSocketError(hostSocket, "leave", http.StatusForbidden, "action_forbidden")
	guestSocket, guestInitial := connect("guest")
	assertSocketError(guestSocket, "control", http.StatusForbidden, "action_forbidden")
	assertSocketError(guestSocket, "add", http.StatusBadRequest, models.CodeValidationFailed)

	if _, err := rooms.Rename(ctx, roomID, host.ID, "Новый сет"); err != nil {
		t.Fatal(err)
	}
	changed := receive(guestSocket)
	if changed.Room == nil || changed.Room.Title != "Новый сет" || changed.Room.Revision != guestInitial.Room.Revision+1 {
		t.Fatalf("room change notification: %+v", changed)
	}
	if err := rooms.Close(ctx, roomID, host.ID); err != nil {
		t.Fatal(err)
	}
	closed := receive(guestSocket)
	if closed.RequestID != 0 || closed.Error == nil || closed.Error.Status != http.StatusGone || closed.Error.Code != "room_closed" {
		t.Fatalf("room closed notification: %+v", closed)
	}
}
