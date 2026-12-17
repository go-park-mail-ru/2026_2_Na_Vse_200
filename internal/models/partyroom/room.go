package partyroom

import (
	"errors"
	"time"

	"2026_2_Na_Vse_200/internal/models"
)

var (
	ErrGone     = errors.New("room unavailable")
	ErrMember   = errors.New("room membership required")
	ErrCooldown = errors.New("guest submission cooldown")
	ErrItem     = errors.New("room item unavailable")
)

type Item struct {
	ID        string
	AddedBy   string
	Track     models.Track
	CanRemove bool
}

type RoomStatus struct {
	ID         string
	Title      string
	ExpiresAt  time.Time
	LeaseUntil time.Time
	Revision   int64
	Playing    bool
	PositionMS int64
	HostOnline bool
}

type CurrentRoom struct {
	ID   string
	Role string
}

type RoomState struct {
	Status RoomStatus
	Owner  models.UserID
	Invite string
	Open   bool
	Lease  string
}

type ItemSet int

const (
	ActiveItems ItemSet = iota + 1
	QueuedItems
	PlayedItems
)

type QueueItem struct {
	Item    Item
	Current bool
	Author  models.UserID
}

type ItemState string

const (
	CurrentItem ItemState = "current"
	PlayedItem  ItemState = "played"
)
