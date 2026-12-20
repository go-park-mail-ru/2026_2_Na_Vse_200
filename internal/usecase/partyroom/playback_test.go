package partyroom_test

import (
	"context"
	"errors"
	"testing"

	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/ports"
	"2026_2_Na_Vse_200/pkg/models"
)

type controlRepository struct {
	ports.PartyRoomRepository
	writer ports.PartyRoomWriter
}

func (r controlRepository) Update(_ context.Context, _ string, run func(ports.PartyRoomWriter) error) error {
	return run(r.writer)
}

type controlWriter struct {
	ports.PartyRoomWriter
	room roommodel.RoomState
}

func (w controlWriter) State(context.Context) (roommodel.RoomState, error) {
	return w.room, nil
}

func TestControlRejectsBeforeQueueWrite(t *testing.T) {
	writer := controlWriter{room: roommodel.RoomState{
		Owner:  "host",
		Open:   true,
		Lease:  "current-lease",
		Status: roommodel.RoomStatus{Revision: 7, HostOnline: true},
	}}
	rooms := partyroom.New(controlRepository{writer: writer})

	tests := []struct {
		name  string
		actor models.UserID
		input partyroom.Control
		want  error
	}{
		{
			name:  "stale queue revision",
			actor: "host",
			input: partyroom.Control{Action: "reorder", Revision: 6, Order: []string{"first", "second"}},
			want:  partyroom.ErrOrder,
		},
		{
			name:  "lease held by another device",
			actor: "host",
			input: partyroom.Control{Action: "heartbeat", Lease: "another-lease"},
			want:  partyroom.ErrBusy,
		},
		{
			name:  "unknown action fails before lease check",
			actor: "host",
			input: partyroom.Control{Action: "unknown", Lease: "another-lease"},
			want:  partyroom.ErrControl,
		},
		{
			name:  "non-host playback command",
			actor: "guest",
			input: partyroom.Control{Action: "next", Lease: "current-lease"},
			want:  roommodel.ErrGone,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := rooms.Control(t.Context(), "room", test.actor, test.input); !errors.Is(err, test.want) {
				t.Fatalf("control error = %v, want %v", err, test.want)
			}
		})
	}
}
