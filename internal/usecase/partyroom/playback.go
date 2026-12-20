package partyroom

import (
	"context"

	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/ports"
	"2026_2_Na_Vse_200/pkg/models"
)

type Control struct {
	Action, Lease, Expected, Item string
	Playing                       bool
	PositionMS                    *int32
	Order                         []string
	Revision                      int64
}

func (u *Usecase) Add(ctx context.Context, id string, actor Actor, item, track string) (Snapshot, error) {
	return u.mutate(ctx, id, actor, "", func(tx ports.PartyRoomWriter, room roommodel.RoomState, name string) error {
		exists, pending, total, err := tx.QueueStats(ctx, item)
		if err != nil || exists {
			return err
		}
		if pending >= MaxQueuedTracks || total >= _maxRoomItems {
			return ErrLimit
		}
		if !actor.Host && room.Owner != actor.Account {
			if err := tx.RecordSubmission(ctx, actor.Account, _guestCooldown); err != nil {
				return err
			}
		}
		return tx.InsertItem(ctx, item, track, name, actor.Account, room.Status.Revision+1)
	})
}

func (u *Usecase) RemoveOwn(ctx context.Context, id string, member models.UserID, item string) (Snapshot, error) {
	return u.mutate(ctx, id, Actor{Account: member}, "", func(tx ports.PartyRoomWriter, _ roommodel.RoomState, _ string) error {
		return tx.RemoveQueued(ctx, item, &member)
	})
}

func (u *Usecase) Control(ctx context.Context, id string, owner models.UserID, input Control) (Snapshot, error) {
	switch input.Action {
	case "heartbeat", "reorder", "remove", "playback", "previous", "next":
	default:
		return Snapshot{}, ErrControl
	}
	return u.mutate(ctx, id, Actor{Account: owner, Host: owner != ""}, input.Lease, func(tx ports.PartyRoomWriter, room roommodel.RoomState, _ string) error {
		switch input.Action {
		case "heartbeat":
			if room.Status.HostOnline && room.Lease != input.Lease {
				return ErrBusy
			}
			position := room.Status.PositionMS
			if input.PositionMS != nil && room.Status.HostOnline && input.Revision == room.Status.Revision {
				position = int64(*input.PositionMS)
			}
			return tx.RenewLease(ctx, input.Lease, _playerLease, room.Status.Playing, position)
		case "reorder":
			if input.Revision != room.Status.Revision {
				return ErrOrder
			}
			return reorderQueue(ctx, tx, input.Order)
		case "remove":
			return tx.RemoveQueued(ctx, input.Item, nil)
		}
		if !room.Status.HostOnline || room.Lease != input.Lease {
			return ErrBusy
		}
		current, err := tx.LatestItem(ctx, roommodel.CurrentItem)
		if err != nil {
			return err
		}
		if current != input.Expected {
			return ErrStale
		}
		switch input.Action {
		case "playback":
			if current == "" {
				return ErrEmpty
			}
			position := room.Status.PositionMS
			if input.PositionMS != nil {
				position = int64(*input.PositionMS)
			}
			return tx.SetPlayback(ctx, input.Playing, position)
		case "previous":
			previous, err := tx.LatestItem(ctx, roommodel.PlayedItem)
			if err != nil {
				return err
			}
			if previous == "" {
				return ErrNoPrevious
			}
			if err := tx.Replay(ctx, previous); err != nil {
				return err
			}
		case "next":
			next, err := tx.Advance(ctx)
			if err != nil {
				return err
			}
			if current == "" && !next {
				return ErrEmpty
			}
		default:
			return ErrControl
		}
		return tx.SetPlayback(ctx, false, 0)
	})
}

func reorderQueue(ctx context.Context, tx ports.PartyRoomWriter, order []string) error {
	items, err := tx.Items(ctx, roommodel.QueuedItems)
	if err != nil {
		return err
	}
	if len(order) != len(items) || len(order) < 2 {
		return ErrOrder
	}
	remaining := make(map[string]bool, len(items))
	for _, item := range items {
		remaining[item.Item.ID] = true
	}
	for _, item := range order {
		if !remaining[item] {
			return ErrOrder
		}
		delete(remaining, item)
	}
	return tx.Reorder(ctx, order)
}
