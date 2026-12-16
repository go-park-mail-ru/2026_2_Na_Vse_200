package partyroom

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"2026_2_Na_Vse_200/internal/models"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/ports"
)

var (
	ErrClosed     = fmt.Errorf("%w: room closed", roommodel.ErrGone)
	ErrFull       = errors.New("room guest limit reached")
	ErrInvite     = errors.New("invalid room invitation")
	ErrBusy       = errors.New("room player on another device")
	ErrStale      = errors.New("room track already changed")
	ErrLimit      = errors.New("room limit reached")
	ErrEmpty      = errors.New("room queue empty")
	ErrNoPrevious = errors.New("room history empty")
	ErrOrder      = errors.New("room queue changed")
	ErrTitle      = errors.New("invalid room title")
	ErrControl    = errors.New("invalid room player control")
)

const (
	_maxGuests      = 150
	MaxQueuedTracks = 100
	_maxRoomItems   = 3000
	_guestCooldown  = 2 * time.Second
	_playerLease    = 25 * time.Second
)

type Snapshot struct {
	Status      roommodel.RoomStatus
	Invite      string
	GuestCount  int
	HasLease    bool
	HasTracks   bool
	HasPrevious bool
	Current     *roommodel.Item
	Queue       []roommodel.Item
}

type Actor struct {
	Account models.UserID
	Host    bool
}

type Playlist struct {
	Title    string
	TrackIDs []string
}

type Usecase struct {
	repo ports.PartyRoomRepository
}

func New(repo ports.PartyRoomRepository) *Usecase {
	return &Usecase{repo: repo}
}

func (u *Usecase) Current(ctx context.Context, account models.UserID) (roommodel.CurrentRoom, error) {
	return u.repo.Current(ctx, account)
}

func (u *Usecase) Create(ctx context.Context, owner models.UserID, title string) (string, error) {
	title, err := roomTitle(title)
	if err != nil {
		return "", err
	}
	return u.repo.Create(ctx, owner, title)
}

func (u *Usecase) Close(ctx context.Context, id string, owner models.UserID) error {
	return u.repo.CloseOwned(ctx, id, owner)
}

func (u *Usecase) Join(ctx context.Context, id, invite string, account models.UserID) error {
	if account == "" {
		return roommodel.ErrMember
	}
	return u.repo.Update(ctx, id, func(tx ports.PartyRoomWriter) error {
		room, err := tx.State(ctx)
		if errors.Is(err, roommodel.ErrGone) {
			return ErrInvite
		}
		if err != nil {
			return err
		}
		if room.Invite != invite {
			return ErrInvite
		}
		if !room.Open {
			return ErrClosed
		}
		if room.Owner == account {
			return nil
		}
		joined, count, err := tx.Membership(ctx, account)
		if err != nil || joined {
			return err
		}
		if count >= _maxGuests {
			return ErrFull
		}
		return tx.AddMember(ctx, account)
	})
}

func (u *Usecase) Leave(ctx context.Context, id string, member models.UserID) error {
	return u.repo.Update(ctx, id, func(tx ports.PartyRoomWriter) error {
		if _, err := openRoom(ctx, tx); err != nil {
			if errors.Is(err, roommodel.ErrGone) {
				return nil
			}
			return err
		}
		return tx.DeleteMember(ctx, member)
	})
}

func (u *Usecase) Get(ctx context.Context, id string, actor Actor) (Snapshot, error) {
	return readRoom(ctx, u.repo, id, actor, func(tx ports.PartyRoomReader, room roommodel.RoomState) (Snapshot, error) {
		return snapshot(ctx, tx, room, actor, "")
	})
}

func (u *Usecase) History(ctx context.Context, id string, actor Actor) ([]roommodel.Item, error) {
	return readRoom(ctx, u.repo, id, actor, func(tx ports.PartyRoomReader, _ roommodel.RoomState) ([]roommodel.Item, error) {
		items, err := tx.Items(ctx, roommodel.PlayedItems)
		if err != nil {
			return nil, err
		}
		result := make([]roommodel.Item, 0, len(items))
		for _, item := range items {
			result = append(result, item.Item)
		}
		return result, nil
	})
}

func (u *Usecase) Playlist(ctx context.Context, id string, member models.UserID) (Playlist, error) {
	return readRoom(ctx, u.repo, id, Actor{Account: member}, func(tx ports.PartyRoomReader, room roommodel.RoomState) (Playlist, error) {
		tracks, err := tx.PlaylistTracks(ctx)
		if err != nil {
			return Playlist{}, err
		}
		result := Playlist{Title: room.Status.Title, TrackIDs: []string{}}
		seen := make(map[string]bool, len(tracks))
		for _, track := range tracks {
			if !seen[track] {
				seen[track] = true
				result.TrackIDs = append(result.TrackIDs, track)
			}
		}
		return result, nil
	})
}

func (u *Usecase) Rename(ctx context.Context, id string, owner models.UserID, title string) (Snapshot, error) {
	title, err := roomTitle(title)
	if err != nil {
		return Snapshot{}, err
	}
	return u.mutate(ctx, id, Actor{Account: owner, Host: owner != ""}, "", func(tx ports.PartyRoomWriter, room roommodel.RoomState, _ string) error {
		if room.Status.Title == title {
			return nil
		}
		return tx.Rename(ctx, title)
	})
}

func readRoom[T any](ctx context.Context, repo ports.PartyRoomRepository, id string, actor Actor,
	read func(ports.PartyRoomReader, roommodel.RoomState) (T, error),
) (T, error) {
	var result T
	err := repo.View(ctx, id, func(tx ports.PartyRoomReader) error {
		room, _, err := roomForActor(ctx, tx, actor)
		if err != nil {
			return err
		}
		result, err = read(tx, room)
		return err
	})
	return result, err
}

func (u *Usecase) mutate(ctx context.Context, id string, actor Actor, lease string,
	run func(ports.PartyRoomWriter, roommodel.RoomState, string) error,
) (Snapshot, error) {
	var result Snapshot
	err := u.repo.Update(ctx, id, func(tx ports.PartyRoomWriter) error {
		room, name, err := roomForActor(ctx, tx, actor)
		if err != nil {
			return err
		}
		if err := run(tx, room, name); err != nil {
			return err
		}
		room, err = openRoom(ctx, tx)
		if err != nil {
			return err
		}
		result, err = snapshot(ctx, tx, room, actor, lease)
		return err
	})
	return result, err
}

func openRoom(ctx context.Context, tx ports.PartyRoomReader) (roommodel.RoomState, error) {
	room, err := tx.State(ctx)
	if err == nil && !room.Open {
		return room, ErrClosed
	}
	room.Status.Playing = room.Status.Playing && room.Status.HostOnline
	return room, err
}

func roomForActor(ctx context.Context, tx ports.PartyRoomReader, actor Actor) (roommodel.RoomState, string, error) {
	room, err := openRoom(ctx, tx)
	if err != nil {
		return room, "", err
	}
	if actor.Account == "" {
		return room, "", roommodel.ErrMember
	}
	if actor.Account == room.Owner {
		return room, "Ведущий", nil
	}
	if actor.Host {
		return room, "", roommodel.ErrGone
	}
	name, err := tx.MemberName(ctx, actor.Account)
	return room, name, err
}

func snapshot(ctx context.Context, tx ports.PartyRoomReader, room roommodel.RoomState, actor Actor, lease string) (Snapshot, error) {
	items, err := tx.Items(ctx, roommodel.ActiveItems)
	if err != nil {
		return Snapshot{}, err
	}
	guests, hasTracks, hasPrevious, err := tx.SnapshotStats(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	state := Snapshot{
		Status:     room.Status,
		GuestCount: guests, HasLease: lease != "" && room.Lease == lease && room.Status.HostOnline,
		HasTracks: hasTracks, HasPrevious: hasPrevious, Queue: []roommodel.Item{},
	}
	if actor.Host {
		state.Invite = room.Invite
	}
	for _, queued := range items {
		item := queued.Item
		if queued.Current {
			state.Current = &item
		} else {
			item.CanRemove = actor.Host || queued.Author == actor.Account
			state.Queue = append(state.Queue, item)
		}
	}
	if state.Current == nil {
		state.Status.Playing = false
		state.Status.PositionMS = 0
	} else if duration := int64(state.Current.Track.DurationMS); duration > 0 {
		state.Status.PositionMS = min(state.Status.PositionMS, duration)
	}
	return state, nil
}

func roomTitle(title string) (string, error) {
	invalid := strings.IndexFunc(title, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == unicode.ReplacementChar
	}) >= 0
	title = strings.TrimFunc(title, func(r rune) bool { return r == '\uFEFF' || unicode.IsSpace(r) })
	if invalid || title == "" || utf8.RuneCountInString(title) > 60 {
		return "", ErrTitle
	}
	return title, nil
}
