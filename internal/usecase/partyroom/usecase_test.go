package partyroom_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/ports"
	"2026_2_Na_Vse_200/pkg/models"
)

type roomRepository struct {
	controlRepository
	title  string
	closed bool
}

func (r *roomRepository) View(_ context.Context, _ string, run func(ports.PartyRoomReader) error) error {
	return run(r.writer)
}

func (r *roomRepository) Create(_ context.Context, _ models.UserID, title string) (string, error) {
	r.title = title
	return "room", nil
}

func (r *roomRepository) Current(context.Context, models.UserID) (roommodel.CurrentRoom, error) {
	return roommodel.CurrentRoom{ID: "room", Role: "host"}, nil
}

func (r *roomRepository) CloseOwned(context.Context, string, models.UserID) error {
	r.closed = true
	return nil
}

type roomWriter struct {
	controlWriter
	stateError              error
	joined                  bool
	guests                  int
	active, played          []roommodel.QueueItem
	playlist                []string
	removedItem             string
	removedBy               *models.UserID
	exists                  bool
	pending                 int
	cooldownError           error
	inserted                roommodel.QueueItem
	submitted               bool
	order                   []string
	current, previous       string
	advanced, advanceResult bool
	replayed                string
}

func (w *roomWriter) State(context.Context) (roommodel.RoomState, error) { return w.room, w.stateError }

func (w *roomWriter) MemberName(_ context.Context, id models.UserID) (string, error) {
	if !w.joined || id != "guest" {
		return "", roommodel.ErrMember
	}
	return "Guest", nil
}

func (w *roomWriter) Membership(context.Context, models.UserID) (bool, int, error) {
	return w.joined, w.guests, nil
}

func (w *roomWriter) AddMember(context.Context, models.UserID) error    { w.joined = true; return nil }
func (w *roomWriter) DeleteMember(context.Context, models.UserID) error { w.joined = false; return nil }

func (w *roomWriter) Items(_ context.Context, set roommodel.ItemSet) ([]roommodel.QueueItem, error) {
	switch set {
	case roommodel.PlayedItems:
		return w.played, nil
	case roommodel.QueuedItems:
		return w.active[1:], nil
	default:
		return w.active, nil
	}
}

func (w *roomWriter) SnapshotStats(context.Context) (int, bool, bool, error) {
	return w.guests, len(w.active) != 0, len(w.played) != 0, nil
}

func (w *roomWriter) PlaylistTracks(context.Context) ([]string, error) { return w.playlist, nil }
func (w *roomWriter) Rename(_ context.Context, title string) error {
	w.room.Status.Title = title
	return nil
}

func (w *roomWriter) QueueStats(context.Context, string) (bool, int, int, error) {
	return w.exists, w.pending, w.pending, nil
}

func (w *roomWriter) RecordSubmission(context.Context, models.UserID, time.Duration) error {
	w.submitted = true
	return w.cooldownError
}

func (w *roomWriter) InsertItem(_ context.Context, item, track, name string, author models.UserID, position int64) error {
	w.inserted = roommodel.QueueItem{Item: roommodel.Item{ID: item, AddedBy: name, Track: models.Track{ID: models.TrackID(track)}}, Author: author}
	w.room.Status.Revision = position
	w.active = append(w.active, w.inserted)
	return nil
}

func (w *roomWriter) RemoveQueued(_ context.Context, id string, author *models.UserID) error {
	w.removedItem, w.removedBy = id, author
	return nil
}

func (w *roomWriter) Reorder(_ context.Context, order []string) error { w.order = order; return nil }

func (w *roomWriter) LatestItem(_ context.Context, state roommodel.ItemState) (string, error) {
	if state == roommodel.PlayedItem {
		return w.previous, nil
	}
	return w.current, nil
}

func (w *roomWriter) Advance(context.Context) (bool, error) {
	w.advanced = true
	return w.advanceResult, nil
}
func (w *roomWriter) Replay(_ context.Context, id string) error { w.replayed = id; return nil }

func (w *roomWriter) RenewLease(ctx context.Context, lease string, _ time.Duration, playing bool, position int64) error {
	w.room.Lease, w.room.Status.HostOnline = lease, true
	return w.SetPlayback(ctx, playing, position)
}

func (w *roomWriter) SetPlayback(_ context.Context, playing bool, position int64) error {
	w.room.Status.Playing, w.room.Status.PositionMS = playing, position
	return nil
}

func sampleRoomWriter() *roomWriter {
	return &roomWriter{
		controlWriter: controlWriter{room: roommodel.RoomState{
			Owner: "host", Invite: "invitation", Open: true, Lease: "lease",
			Status: roommodel.RoomStatus{Title: "Original", Revision: 7, HostOnline: true, Playing: true, PositionMS: 2000},
		}},
		active: []roommodel.QueueItem{
			{Item: roommodel.Item{ID: "current", Track: models.Track{DurationMS: 1500}}, Current: true},
			{Item: roommodel.Item{ID: "first"}, Author: "guest"},
			{Item: roommodel.Item{ID: "second"}, Author: "another"},
		},
		played:  []roommodel.QueueItem{{Item: roommodel.Item{ID: "played"}}},
		current: "current", previous: "played",
	}
}

func TestRoomMembershipAndSnapshots(t *testing.T) {
	w := sampleRoomWriter()
	repo := &roomRepository{controlRepository: controlRepository{writer: w}}
	rooms := partyroom.New(repo)
	ctx := t.Context()
	for _, invalid := range []string{" ", "bad\ntitle", strings.Repeat("x", 61)} {
		if _, err := rooms.Create(ctx, "host", invalid); !errors.Is(err, partyroom.ErrTitle) {
			t.Fatalf("Create(%q) error = %v", invalid, err)
		}
	}
	id, err := rooms.Create(ctx, "host", "\uFEFF  Listening party ")
	if err != nil || id != "room" || repo.title != "Listening party" {
		t.Fatalf("Create = %q, %v; stored title %q", id, err, repo.title)
	}
	if current, err := rooms.Current(ctx, "host"); err != nil || current.ID != id || current.Role != "host" {
		t.Fatalf("Current = %+v, %v", current, err)
	}
	for _, tt := range []struct {
		who    models.UserID
		invite string
		guests int
		want   error
	}{
		{"", "invitation", 0, roommodel.ErrMember},
		{"guest", "wrong", 0, partyroom.ErrInvite},
		{"guest", "invitation", 150, partyroom.ErrFull},
		{"host", "invitation", 150, nil},
		{"guest", "invitation", 149, nil},
		{"guest", "invitation", 150, nil},
	} {
		w.guests = tt.guests
		if err := rooms.Join(ctx, id, tt.invite, tt.who); !errors.Is(err, tt.want) {
			t.Fatalf("Join for %q with %d guests = %v, want %v", tt.who, tt.guests, err, tt.want)
		}
	}
	host := partyroom.Actor{Account: "host", Host: true}
	guest := partyroom.Actor{Account: "guest"}
	hostState, err := rooms.Get(ctx, id, host)
	if err != nil || hostState.Invite != "invitation" || hostState.Current == nil ||
		hostState.Status.PositionMS != 1500 || !hostState.HasTracks || !hostState.HasPrevious ||
		len(hostState.Queue) != 2 || !hostState.Queue[1].CanRemove {
		t.Fatalf("host snapshot = %+v, %v", hostState, err)
	}
	w.room.Status.HostOnline = false
	guestState, err := rooms.Get(ctx, id, guest)
	if err != nil || guestState.Invite != "" || guestState.Status.Playing || len(guestState.Queue) != 2 ||
		!guestState.Queue[0].CanRemove || guestState.Queue[1].CanRemove {
		t.Fatalf("guest snapshot = %+v, %v", guestState, err)
	}
	if history, err := rooms.History(ctx, id, guest); err != nil || len(history) != 1 || history[0].ID != "played" {
		t.Fatalf("history = %+v, %v", history, err)
	}
	w.playlist = []string{"a", "b", "a", "c"}
	if list, err := rooms.Playlist(ctx, id, "guest"); err != nil || list.Title != "Original" || !slices.Equal(list.TrackIDs, []string{"a", "b", "c"}) {
		t.Fatalf("playlist = %+v, %v", list, err)
	}
	if state, err := rooms.Rename(ctx, id, "host", " Updated "); err != nil || state.Status.Title != "Updated" {
		t.Fatalf("rename = %+v, %v", state, err)
	}
	if _, err := rooms.Rename(ctx, id, "host", "Updated"); err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Rename(ctx, id, "host", ""); !errors.Is(err, partyroom.ErrTitle) {
		t.Fatalf("invalid rename = %v", err)
	}
	if err := rooms.Leave(ctx, id, "guest"); err != nil || w.joined {
		t.Fatalf("leave = %v; joined = %v", err, w.joined)
	}
	if _, err := rooms.Get(ctx, id, guest); !errors.Is(err, roommodel.ErrMember) {
		t.Fatalf("guest access after leaving = %v", err)
	}
	if _, err := rooms.Get(ctx, id, partyroom.Actor{}); !errors.Is(err, roommodel.ErrMember) {
		t.Fatalf("anonymous access = %v", err)
	}
	if err := rooms.Close(ctx, id, "host"); err != nil || !repo.closed {
		t.Fatalf("close = %v; closed = %v", err, repo.closed)
	}
	w.room.Open = false
	if err := rooms.Join(ctx, id, "invitation", "guest"); !errors.Is(err, partyroom.ErrClosed) {
		t.Fatalf("join closed room = %v", err)
	}
	if err := rooms.Leave(ctx, id, "guest"); err != nil {
		t.Fatalf("leaving a closed room = %v", err)
	}
	w.stateError = roommodel.ErrGone
	if err := rooms.Join(ctx, id, "invitation", "guest"); !errors.Is(err, partyroom.ErrInvite) {
		t.Fatalf("join missing room = %v", err)
	}
}

func TestRoomQueueMutations(t *testing.T) {
	w := sampleRoomWriter()
	w.joined = true
	rooms := partyroom.New(controlRepository{writer: w})
	ctx := t.Context()
	guest := partyroom.Actor{Account: "guest"}
	w.pending = partyroom.MaxQueuedTracks
	if _, err := rooms.Add(ctx, "room", guest, "new", "track"); !errors.Is(err, partyroom.ErrLimit) || w.submitted {
		t.Fatalf("queue limit = %v; submitted = %v", err, w.submitted)
	}
	w.pending = 2
	w.cooldownError = roommodel.ErrCooldown
	if _, err := rooms.Add(ctx, "room", guest, "new", "track"); !errors.Is(err, roommodel.ErrCooldown) || w.inserted.Item.ID != "" {
		t.Fatalf("cooldown = %v; inserted = %+v", err, w.inserted)
	}
	w.cooldownError = nil
	state, err := rooms.Add(ctx, "room", guest, "new", "track")
	if err != nil || w.inserted.Author != "guest" || w.inserted.Item.AddedBy != "Guest" ||
		w.inserted.Item.Track.ID != "track" || state.Status.Revision != 8 || len(state.Queue) != 3 {
		t.Fatalf("add = %+v, %v; inserted = %+v", state, err, w.inserted)
	}
	w.exists, w.submitted = true, false
	if state, err := rooms.Add(ctx, "room", guest, "new", "track"); err != nil || w.submitted || len(state.Queue) != 3 {
		t.Fatalf("duplicate add = %+v, %v; submitted = %v", state, err, w.submitted)
	}
	if _, err := rooms.RemoveOwn(ctx, "room", "guest", "new"); err != nil || w.removedItem != "new" ||
		w.removedBy == nil || *w.removedBy != "guest" {
		t.Fatalf("guest remove = %q, %v, %v", w.removedItem, w.removedBy, err)
	}
}

func TestRoomPlayerCommands(t *testing.T) {
	w := sampleRoomWriter()
	rooms := partyroom.New(controlRepository{writer: w})
	run := func(input partyroom.Control, want error) partyroom.Snapshot {
		t.Helper()
		state, err := rooms.Control(t.Context(), "room", "host", input)
		if !errors.Is(err, want) {
			t.Fatalf("%s error = %v, want %v", input.Action, err, want)
		}
		return state
	}
	position := int32(900)
	state := run(partyroom.Control{Action: "heartbeat", Lease: "lease", Revision: 7, PositionMS: &position}, nil)
	if !state.HasLease || state.Status.PositionMS != 900 {
		t.Fatalf("renewed lease = %+v", state)
	}
	run(partyroom.Control{Action: "reorder", Revision: 7, Order: []string{"first", "first"}}, partyroom.ErrOrder)
	run(partyroom.Control{Action: "reorder", Revision: 7, Order: []string{"first"}}, partyroom.ErrOrder)
	order := []string{"second", "first"}
	run(partyroom.Control{Action: "reorder", Revision: 7, Order: order}, nil)
	if !slices.Equal(w.order, order) {
		t.Fatalf("stored order = %v, want %v", w.order, order)
	}
	run(partyroom.Control{Action: "remove", Item: "first"}, nil)
	if w.removedItem != "first" || w.removedBy != nil {
		t.Fatalf("host removal = %q by %v", w.removedItem, w.removedBy)
	}
	run(partyroom.Control{Action: "next", Lease: "wrong"}, partyroom.ErrBusy)
	run(partyroom.Control{Action: "next", Lease: "lease", Expected: "stale"}, partyroom.ErrStale)
	state = run(partyroom.Control{Action: "playback", Lease: "lease", Expected: "current", PositionMS: &position, Playing: true}, nil)
	if !state.Status.Playing || state.Status.PositionMS != 900 {
		t.Fatalf("playing state = %+v", state.Status)
	}
	state = run(partyroom.Control{Action: "previous", Lease: "lease", Expected: "current"}, nil)
	if w.replayed != "played" || state.Status.Playing || state.Status.PositionMS != 0 {
		t.Fatalf("previous = %q; playback = %+v", w.replayed, state.Status)
	}
	w.previous = ""
	run(partyroom.Control{Action: "previous", Lease: "lease", Expected: "current"}, partyroom.ErrNoPrevious)
	run(partyroom.Control{Action: "next", Lease: "lease", Expected: "current"}, nil)
	if !w.advanced {
		t.Fatal("queue did not advance")
	}
	w.current, w.active = "", nil
	run(partyroom.Control{Action: "playback", Lease: "lease"}, partyroom.ErrEmpty)
	run(partyroom.Control{Action: "next", Lease: "lease"}, partyroom.ErrEmpty)
	w.advanceResult = true
	state = run(partyroom.Control{Action: "next", Lease: "lease"}, nil)
	if state.Status.Playing || state.Status.PositionMS != 0 {
		t.Fatalf("reset playback = %+v", state.Status)
	}
}
