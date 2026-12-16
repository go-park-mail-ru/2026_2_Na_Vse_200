package ports

import (
	"context"
	"time"

	"2026_2_Na_Vse_200/internal/models"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
)

type PartyRoomRepository interface {
	Current(context.Context, models.UserID) (roommodel.CurrentRoom, error)
	Create(context.Context, models.UserID, string) (string, error)
	CloseOwned(context.Context, string, models.UserID) error
	View(context.Context, string, func(PartyRoomReader) error) error
	Update(context.Context, string, func(PartyRoomWriter) error) error
}

type PartyRoomReader interface {
	State(context.Context) (roommodel.RoomState, error)
	MemberName(context.Context, models.UserID) (string, error)
	Membership(context.Context, models.UserID) (joined bool, count int, err error)
	Items(context.Context, roommodel.ItemSet) ([]roommodel.QueueItem, error)
	SnapshotStats(context.Context) (guests int, hasTracks, hasPrevious bool, err error)
	PlaylistTracks(context.Context) ([]string, error)
}

type PartyRoomWriter interface {
	PartyRoomReader
	AddMember(context.Context, models.UserID) error
	DeleteMember(context.Context, models.UserID) error
	QueueStats(ctx context.Context, item string) (exists bool, pending, total int, err error)
	RecordSubmission(context.Context, models.UserID, time.Duration) error
	InsertItem(ctx context.Context, item, track, name string, author models.UserID, position int64) error
	Rename(context.Context, string) error
	RemoveQueued(ctx context.Context, item string, author *models.UserID) error
	Reorder(context.Context, []string) error
	LatestItem(context.Context, roommodel.ItemState) (string, error)
	Advance(context.Context) (bool, error)
	Replay(context.Context, string) error
	RenewLease(context.Context, string, time.Duration, bool, int64) error
	SetPlayback(context.Context, bool, int64) error
}
