package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"uuid"

	"2026_2_Na_Vse_200/internal/models"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/repository/postgres"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
)

func TestPartyRoomLifecycle(t *testing.T) {
	pool, connectAgain := sessionTestDatabase(t)
	ctx := t.Context()
	host := sessionTestUser(t, pool)
	other := sessionTestUser(t, pool)
	owner := partyroom.Actor{Account: host.ID, Host: true}
	store := partyroom.New(postgres.NewPartyRoomRepo(pool))
	roomID, err := store.Create(ctx, host.ID, "Вечерний сет")
	if err != nil {
		t.Fatal(err)
	}
	if id, err := store.Create(ctx, host.ID, "Повтор"); err != nil || id != roomID {
		t.Fatalf("repeated create = %q, %v", id, err)
	}
	room, err := store.Get(ctx, roomID, owner)
	if err != nil || room.Invite == "" || room.Status.Title != "Вечерний сет" {
		t.Fatalf("host initial snapshot = %+v, %v", room, err)
	}
	if _, err := store.Get(ctx, roomID, partyroom.Actor{Account: other.ID, Host: true}); !errors.Is(err, roommodel.ErrGone) {
		t.Fatalf("wrong owner: %v", err)
	}
	if _, err := store.Get(ctx, roomID, partyroom.Actor{}); !errors.Is(err, roommodel.ErrMember) {
		t.Fatalf("anonymous access: %v", err)
	}
	guest := partyroom.Actor{Account: other.ID}
	if _, err := store.Get(ctx, roomID, guest); !errors.Is(err, roommodel.ErrMember) {
		t.Fatalf("account without membership: %v", err)
	}
	if err := store.Join(ctx, roomID, uuid.New().String(), other.ID); !errors.Is(err, partyroom.ErrInvite) {
		t.Fatalf("wrong invitation: %v", err)
	}
	for _, writer := range []*partyroom.Usecase{store, partyroom.New(postgres.NewPartyRoomRepo(connectAgain(t)))} {
		if err := writer.Join(ctx, roomID, room.Invite, other.ID); err != nil {
			t.Fatal(err)
		}
	}
	room, err = store.Get(ctx, roomID, owner)
	if err != nil || room.GuestCount != 1 {
		t.Fatalf("duplicate membership: %+v, %v", room, err)
	}
	if _, err := store.Control(ctx, roomID, other.ID, partyroom.Control{Action: "heartbeat", Lease: uuid.New().String()}); !errors.Is(err, roommodel.ErrGone) {
		t.Fatalf("member controls playback: %v", err)
	}

	var mediaID, trackID, unpublished string
	if err := pool.QueryRow(ctx, `INSERT INTO media_file (storage_key, mime_type, byte_size, duration_ms)
		VALUES ('party/test.wav', 'audio/wav', 16, 2000) RETURNING id::text`).Scan(&mediaID); err != nil {
		t.Fatal(err)
	}
	addTrack := func(title, status string, dest *string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `INSERT INTO track (uploader_id, title, audio_file_id, status)
			VALUES ($1::uuid, $2, $3::uuid, $4) RETURNING id::text`, host.ID, title, mediaID, status).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	addTrack("Тестовый трек", "published", &trackID)
	addTrack("Черновик", "draft", &unpublished)
	if _, err := store.Add(ctx, roomID, guest, uuid.New().String(), unpublished); !errors.Is(err, models.ErrTrackNotFound) {
		t.Fatalf("unpublished add: %v", err)
	}

	one := uuid.New().String()
	room, err = store.Add(ctx, roomID, guest, one, trackID)
	if err != nil || len(room.Queue) != 1 || room.Invite != "" || room.Queue[0].AddedBy != other.DisplayName {
		t.Fatalf("guest snapshot = %+v, %v", room, err)
	}
	room, err = store.Add(ctx, roomID, guest, one, trackID)
	if err != nil || len(room.Queue) != 1 {
		t.Fatalf("duplicate request changed queue: %+v, %v", room, err)
	}
	if _, err := store.Add(ctx, roomID, guest, uuid.New().String(), trackID); !errors.Is(err, roommodel.ErrCooldown) {
		t.Fatalf("guest cooldown: %v", err)
	}

	var parallel sync.WaitGroup
	errs := make(chan error, 2)
	second := partyroom.New(postgres.NewPartyRoomRepo(connectAgain(t)))
	for _, writer := range []*partyroom.Usecase{store, second} {
		parallel.Go(func() {
			_, err := writer.Add(ctx, roomID, owner, uuid.New().String(), trackID)
			errs <- err
		})
	}
	parallel.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	room, err = second.Get(ctx, roomID, guest)
	if err != nil || len(room.Queue) != 3 || room.Queue[0].ID != one {
		t.Fatalf("concurrent queue = %+v, %v", room, err)
	}

	lease, anotherLease := uuid.New().String(), uuid.New().String()
	run := func(action, expected string) (partyroom.Snapshot, error) {
		return store.Control(ctx, roomID, host.ID, partyroom.Control{Action: action, Lease: lease, Expected: expected, Playing: true})
	}
	if _, err := run("next", ""); !errors.Is(err, partyroom.ErrBusy) {
		t.Fatalf("play without lease: %v", err)
	}
	if room, err = run("heartbeat", ""); err != nil || !room.HasLease {
		t.Fatalf("heartbeat: %+v, %v", room, err)
	}
	if _, err := second.Control(ctx, roomID, host.ID, partyroom.Control{Action: "heartbeat", Lease: anotherLease}); !errors.Is(err, partyroom.ErrBusy) {
		t.Fatalf("second host: %v", err)
	}
	if room, err = run("next", ""); err != nil || room.Current == nil || room.Current.ID != one || len(room.Queue) != 2 {
		t.Fatalf("start: %+v, %v", room, err)
	}
	if _, err := run("next", ""); !errors.Is(err, partyroom.ErrStale) {
		t.Fatalf("retried advance should not skip another track: %v", err)
	}
	if room, err = run("playback", one); err != nil || !room.Status.Playing {
		t.Fatalf("play: %+v, %v", room, err)
	}
	if room, err = second.Get(ctx, roomID, guest); err != nil || !room.Status.Playing || room.Invite != "" {
		t.Fatalf("read playing from another pool: %+v, %v", room, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE music_room SET lease_until = clock_timestamp() WHERE id = $1::uuid", roomID); err != nil {
		t.Fatal(err)
	}
	if room, err = second.Get(ctx, roomID, guest); err != nil || room.Status.Playing || room.Status.HostOnline {
		t.Fatalf("expired lease still shows playing: %+v, %v", room, err)
	}
	if err := store.Close(ctx, roomID, other.ID); !errors.Is(err, roommodel.ErrGone) {
		t.Fatalf("other account closes room: %v", err)
	}
	if err := store.Close(ctx, roomID, host.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, roomID, guest); !errors.Is(err, roommodel.ErrGone) {
		t.Fatalf("closed room still reachable: %v", err)
	}
}

func TestPartyRoomExpiresAndCanBeReplaced(t *testing.T) {
	pool, _ := sessionTestDatabase(t)
	ctx := t.Context()
	host := sessionTestUser(t, pool)
	store := partyroom.New(postgres.NewPartyRoomRepo(pool))
	old, err := store.Create(ctx, host.ID, "Истёкшая комната")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE music_room SET expires_at = clock_timestamp() WHERE id = $1::uuid", old); err != nil {
		t.Fatal(err)
	}
	if id, err := store.Current(ctx, host.ID); err != nil || id.ID != "" {
		t.Fatalf("expired room returned as current: %q, %v", id, err)
	}
	if id, err := store.Create(ctx, host.ID, "Новая комната"); err != nil || id == "" || id == old {
		t.Fatalf("expired room blocks creation: %q, %v", id, err)
	}
}

func TestPartyRoomReorderAndHistory(t *testing.T) {
	pool, connectAgain := sessionTestDatabase(t)
	ctx := t.Context()
	host, guest, stranger := sessionTestUser(t, pool), sessionTestUser(t, pool), sessionTestUser(t, pool)
	store, reader := partyroom.New(postgres.NewPartyRoomRepo(pool)), partyroom.New(postgres.NewPartyRoomRepo(connectAgain(t)))
	owner, member := partyroom.Actor{Account: host.ID, Host: true}, partyroom.Actor{Account: guest.ID}
	id, err := store.Create(ctx, host.ID, "Очередь")
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.Get(ctx, id, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Join(ctx, id, state.Invite, guest.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.History(ctx, id, partyroom.Actor{Account: stranger.ID}); !errors.Is(err, roommodel.ErrMember) {
		t.Fatalf("history for stranger: %v", err)
	}

	var media, track string
	if err := pool.QueryRow(ctx, `INSERT INTO media_file (storage_key, mime_type, byte_size, duration_ms)
		VALUES ('party/reorder.wav', 'audio/wav', 16, 2000) RETURNING id::text`).Scan(&media); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO track (uploader_id, title, audio_file_id, status)
		VALUES ($1::uuid, 'Трек', $2::uuid, 'published') RETURNING id::text`, host.ID, media).Scan(&track); err != nil {
		t.Fatal(err)
	}
	first, second := uuid.New().String(), uuid.New().String()
	for _, item := range []string{first, second} {
		if _, err := store.Add(ctx, id, owner, item, track); err != nil {
			t.Fatal(err)
		}
	}
	third := uuid.New().String()
	state, err = store.Add(ctx, id, owner, third, track)
	if err != nil {
		t.Fatal(err)
	}
	reorder := partyroom.Control{Action: "reorder", Revision: state.Status.Revision, Order: []string{third, second, first}}
	if _, err := reader.Control(ctx, id, guest.ID, reorder); !errors.Is(err, roommodel.ErrGone) {
		t.Fatalf("member reorders queue: %v", err)
	}
	duplicate := reorder
	duplicate.Order = []string{third, second, third}
	if _, err := store.Control(ctx, id, host.ID, duplicate); !errors.Is(err, partyroom.ErrOrder) {
		t.Fatalf("duplicate queue item: %v", err)
	}
	state, err = store.Control(ctx, id, host.ID, reorder)
	if err != nil || len(state.Queue) != 3 || state.Queue[0].ID != third ||
		state.Queue[1].ID != second || state.Queue[2].ID != first {
		t.Fatalf("drag reordered queue: %+v, %v", state.Queue, err)
	}
	if _, err := store.Control(ctx, id, host.ID, reorder); !errors.Is(err, partyroom.ErrOrder) {
		t.Fatalf("stale reorder: %v", err)
	}
	if _, err := store.Control(ctx, id, host.ID, partyroom.Control{Action: "remove", Item: third}); err != nil {
		t.Fatal(err)
	}
	lease := uuid.New().String()
	for _, command := range []partyroom.Control{
		{Action: "heartbeat", Lease: lease},
		{Action: "next", Lease: lease},
		{Action: "next", Lease: lease, Expected: second},
		{Action: "next", Lease: lease, Expected: first},
	} {
		if _, err := store.Control(ctx, id, host.ID, command); err != nil {
			t.Fatal(err)
		}
	}
	history, err := reader.History(ctx, id, member)
	if err != nil || len(history) != 2 || history[0].ID != first || history[1].ID != second {
		t.Fatalf("history order: %+v, %v", history, err)
	}
	replayed := uuid.New().String()
	if state, err = reader.Add(ctx, id, member, replayed, string(history[0].Track.ID)); err != nil ||
		len(state.Queue) != 1 || state.Queue[0].ID != replayed {
		t.Fatalf("add from history: %+v, %v", state.Queue, err)
	}
	hostItem := uuid.New().String()
	if _, err := store.Add(ctx, id, owner, hostItem, track); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.RemoveOwn(ctx, id, guest.ID, hostItem); !errors.Is(err, roommodel.ErrItem) {
		t.Fatalf("guest removes host's track: %v", err)
	}
	state, err = store.Control(ctx, id, host.ID, partyroom.Control{Action: "previous", Lease: lease})
	if err != nil || state.Current == nil || state.Current.ID != first || state.Status.Playing {
		t.Fatalf("replay restores the most recently played item: %+v, %v", state, err)
	}
	playlist, err := reader.Playlist(ctx, id, guest.ID)
	if err != nil || len(playlist.TrackIDs) != 1 || playlist.TrackIDs[0] != track {
		t.Fatalf("room playlist should contain one copy of the track: %+v, %v", playlist, err)
	}
	if state, err = reader.RemoveOwn(ctx, id, guest.ID, replayed); err != nil || len(state.Queue) != 1 || state.Queue[0].ID != hostItem {
		t.Fatalf("guest removes own queued track: %+v, %v", state, err)
	}
}
