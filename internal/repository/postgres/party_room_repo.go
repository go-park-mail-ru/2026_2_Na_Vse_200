package postgres

import (
	"context"
	"errors"
	"fmt"

	"2026_2_Na_Vse_200/internal/models"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"2026_2_Na_Vse_200/internal/usecase/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PartyRoomRepo struct {
	pool *pgxpool.Pool
}

func NewPartyRoomRepo(pool *pgxpool.Pool) *PartyRoomRepo {
	return &PartyRoomRepo{pool: pool}
}

func (r *PartyRoomRepo) Current(ctx context.Context, account models.UserID) (roommodel.CurrentRoom, error) {
	var room roommodel.CurrentRoom
	err := r.pool.QueryRow(ctx, `
		SELECT id::text, role FROM (
			SELECT id, 'host' AS role, 0 AS priority, created_at AS joined_at
			FROM music_room
			WHERE owner_id = $1::uuid AND closed_at IS NULL AND expires_at > now()
			UNION ALL
			SELECT r.id, 'guest', 1, m.joined_at
			FROM music_room_member m JOIN music_room r ON r.id = m.room_id
			WHERE m.account_id = $1::uuid AND r.closed_at IS NULL AND r.expires_at > now()
		) active
		ORDER BY priority, joined_at DESC, id LIMIT 1`, account).Scan(&room.ID, &room.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return roommodel.CurrentRoom{}, nil
	}
	return room, err
}

func (r *PartyRoomRepo) Create(ctx context.Context, owner models.UserID, title string) (string, error) {
	var id string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM music_room WHERE id IN
			(SELECT id FROM music_room WHERE expires_at < clock_timestamp() - interval '24 hours'
			ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE music_room SET closed_at = clock_timestamp()
			WHERE owner_id = $1::uuid AND closed_at IS NULL AND expires_at <= clock_timestamp()`, owner); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO music_room (owner_id, title) VALUES ($1::uuid, $2)
			ON CONFLICT (owner_id) WHERE closed_at IS NULL DO UPDATE SET owner_id = EXCLUDED.owner_id
			RETURNING id::text`, owner, title).Scan(&id)
	})
	return id, err
}

func (r *PartyRoomRepo) CloseOwned(ctx context.Context, id string, owner models.UserID) error {
	closed, err := r.pool.Exec(ctx, `UPDATE music_room SET closed_at = COALESCE(closed_at, clock_timestamp()),
		playing = false, lease_until = NULL WHERE id = $1::uuid AND owner_id = $2::uuid`, id, owner)
	if err == nil && closed.RowsAffected() == 0 {
		return roommodel.ErrGone
	}
	return err
}

func (r *PartyRoomRepo) View(ctx context.Context, id string, run func(ports.PartyRoomReader) error) error {
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, r.pool, options, func(tx pgx.Tx) error {
		return run(&partyRoomTx{tx: tx, id: id})
	})
}

func (r *PartyRoomRepo) Update(ctx context.Context, id string, run func(ports.PartyRoomWriter) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		return run(&partyRoomTx{tx: tx, id: id, forUpdate: true})
	})
}

type partyRoomTx struct {
	tx        pgx.Tx
	id        string
	forUpdate bool
}

func (r *partyRoomTx) State(ctx context.Context) (roommodel.RoomState, error) {
	query := `SELECT id::text, owner_id::text, invite::text, title, expires_at, revision,
		closed_at IS NULL AND expires_at > clock_timestamp(),
		COALESCE(lease_id::text, ''), COALESCE(lease_until, 'epoch'::timestamptz), COALESCE(lease_until > clock_timestamp(), false), playing,
		playback_position_ms + CASE WHEN playing AND lease_until IS NOT NULL
			THEN GREATEST(0, floor(EXTRACT(EPOCH FROM (LEAST(clock_timestamp(), lease_until) - playback_updated_at)) * 1000)::bigint)
			ELSE 0 END
		FROM music_room WHERE id = $1::uuid`
	if r.forUpdate {
		query += " FOR UPDATE"
	}
	var room roommodel.RoomState
	err := r.tx.QueryRow(ctx, query, r.id).Scan(&room.Status.ID, &room.Owner, &room.Invite, &room.Status.Title,
		&room.Status.ExpiresAt, &room.Status.Revision, &room.Open, &room.Lease, &room.Status.LeaseUntil, &room.Status.HostOnline, &room.Status.Playing, &room.Status.PositionMS)
	if errors.Is(err, pgx.ErrNoRows) {
		return roommodel.RoomState{}, roommodel.ErrGone
	}
	return room, err
}

func (r *partyRoomTx) MemberName(ctx context.Context, account models.UserID) (string, error) {
	var name string
	err := r.tx.QueryRow(ctx, `SELECT left(a.display_name, 32) FROM music_room_member m
		JOIN account a ON a.id = m.account_id
		WHERE m.room_id = $1::uuid AND m.account_id = $2::uuid`, r.id, account).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", roommodel.ErrMember
	}
	return name, err
}

func (r *partyRoomTx) Membership(ctx context.Context, account models.UserID) (joined bool, count int, err error) {
	err = r.tx.QueryRow(ctx, `SELECT COALESCE(bool_or(account_id = $2::uuid), false), count(*)
		FROM music_room_member WHERE room_id = $1::uuid`, r.id, account).Scan(&joined, &count)
	return
}

func (r *partyRoomTx) SnapshotStats(ctx context.Context) (guests int, hasTracks, hasPrevious bool, err error) {
	err = r.tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM music_room_member WHERE room_id = $1::uuid),
		count(*) > 0, COALESCE(bool_or(q.state = 'played'), false)
		FROM music_room_queue q JOIN track t ON t.id = q.track_id AND t.status = 'published'
		WHERE q.room_id = $1::uuid AND q.state IN ('current', 'queued', 'played')`, r.id).Scan(&guests, &hasTracks, &hasPrevious)
	return
}

func (r *partyRoomTx) Items(ctx context.Context, set roommodel.ItemSet) ([]roommodel.QueueItem, error) {
	var filter string
	switch set {
	case roommodel.ActiveItems:
		filter = " AND q.state IN ('current', 'queued') ORDER BY q.position"
	case roommodel.QueuedItems:
		filter = " AND q.state = 'queued' ORDER BY q.position"
	case roommodel.PlayedItems:
		filter = " AND q.state = 'played' ORDER BY q.position DESC"
	default:
		return nil, fmt.Errorf("unsupported room item set %d", set)
	}
	rows, err := r.tx.Query(ctx, `
		SELECT q.id::text, q.added_by, q.state = 'current', COALESCE(q.added_by_account_id::text, ''), t.id::text, t.title, t.cover_file_id::text,
			COALESCE(m.duration_ms, 0), COALESCE(artists.names, ARRAY[]::text[])
		FROM music_room_queue q
		JOIN track t ON t.id = q.track_id AND t.status = 'published'
		JOIN media_file m ON m.id = t.audio_file_id
		LEFT JOIN LATERAL (
			SELECT array_agg(a.name ORDER BY a.name, a.id) AS names
			FROM track_artist ta JOIN artist a ON a.id = ta.artist_id WHERE ta.track_id = t.id
		) artists ON true
		WHERE q.room_id = $1::uuid`+filter, r.id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (roommodel.QueueItem, error) {
		var item roommodel.QueueItem
		var artists []string
		err := row.Scan(&item.Item.ID, &item.Item.AddedBy, &item.Current, &item.Author, &item.Item.Track.ID, &item.Item.Track.Title,
			&item.Item.Track.CoverFileID, &item.Item.Track.DurationMS, &artists)
		for _, name := range artists {
			item.Item.Track.Artists = append(item.Item.Track.Artists, models.ArtistRef{Name: name})
		}
		return item, err
	})
}

func (r *partyRoomTx) PlaylistTracks(ctx context.Context) ([]string, error) {
	rows, err := r.tx.Query(ctx, `SELECT q.track_id::text FROM music_room_queue q
		JOIN track t ON t.id = q.track_id AND t.status = 'published'
		WHERE q.room_id = $1::uuid AND q.state IN ('played', 'current', 'queued')
		ORDER BY CASE q.state WHEN 'played' THEN 0 WHEN 'current' THEN 1 ELSE 2 END, q.position`, r.id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *partyRoomTx) AddMember(ctx context.Context, account models.UserID) error {
	return r.change(ctx, nil, `INSERT INTO music_room_member (room_id, account_id) VALUES ($1::uuid, $2::uuid)`, r.id, account)
}

func (r *partyRoomTx) DeleteMember(ctx context.Context, account models.UserID) error {
	return r.change(ctx, nil, `DELETE FROM music_room_member WHERE room_id = $1::uuid AND account_id = $2::uuid`, r.id, account)
}

func (r *partyRoomTx) change(ctx context.Context, ifMissing error, query string, args ...any) error {
	changed, err := r.tx.Exec(ctx, query, args...)
	if err != nil {
		return err
	}
	if changed.RowsAffected() == 0 {
		return ifMissing
	}
	_, err = r.tx.Exec(ctx, `UPDATE music_room SET revision = revision + 1 WHERE id = $1::uuid`, r.id)
	return err
}

func (r *partyRoomTx) Rename(ctx context.Context, title string) error {
	_, err := r.tx.Exec(ctx, `UPDATE music_room SET title = $2, revision = revision + 1 WHERE id = $1::uuid`, r.id, title)
	return err
}
