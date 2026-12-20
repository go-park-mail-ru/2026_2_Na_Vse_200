package postgres

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"
)

type PartyRoomChanges struct {
	pool  *pgxpool.Pool
	mu    sync.Mutex
	rooms map[string]map[chan struct{}]struct{}
}

func NewPartyRoomChanges(pool *pgxpool.Pool) *PartyRoomChanges {
	return &PartyRoomChanges{pool: pool, rooms: make(map[string]map[chan struct{}]struct{})}
}

func (s *PartyRoomChanges) Subscribe(id string) (<-chan struct{}, func()) {
	changes := make(chan struct{}, 1)
	s.mu.Lock()
	if s.rooms[id] == nil {
		s.rooms[id] = make(map[chan struct{}]struct{})
	}
	s.rooms[id][changes] = struct{}{}
	s.mu.Unlock()

	return changes, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.rooms[id], changes)
		if len(s.rooms[id]) == 0 {
			delete(s.rooms, id)
		}
	}
}

func signalRoomChanges(subscribers map[chan struct{}]struct{}) {
	for changes := range subscribers {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
}

func (s *PartyRoomChanges) Watch(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.listen(ctx); err != nil && ctx.Err() == nil {
			zerolog.Ctx(ctx).Warn().Err(err).Msg("room notifications disconnected")
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (s *PartyRoomChanges) listen(ctx context.Context) error {
	connect, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(connect, s.pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(cleanup)
	}()
	if _, err := conn.Exec(connect, "LISTEN music_room_change"); err != nil {
		return err
	}
	s.mu.Lock()
	for _, subscribers := range s.rooms {
		signalRoomChanges(subscribers)
	}
	s.mu.Unlock()
	for {
		event, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		s.mu.Lock()
		signalRoomChanges(s.rooms[event.Payload])
		s.mu.Unlock()
	}
}
