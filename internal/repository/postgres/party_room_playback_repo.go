package postgres

import (
	"context"
	"errors"
	"time"

	"2026_2_Na_Vse_200/internal/models"
	roommodel "2026_2_Na_Vse_200/internal/models/partyroom"
	"github.com/jackc/pgx/v5"
)

func (r *partyRoomTx) QueueStats(ctx context.Context, item string) (exists bool, pending, total int, err error) {
	err = r.tx.QueryRow(ctx, `SELECT COALESCE(bool_or(id = $2::uuid), false),
		count(*) FILTER (WHERE state = 'queued'), count(*)
		FROM music_room_queue WHERE room_id = $1::uuid`, r.id, item).Scan(&exists, &pending, &total)
	return
}

func (r *partyRoomTx) RecordSubmission(ctx context.Context, account models.UserID, cooldown time.Duration) error {
	updated, err := r.tx.Exec(ctx, `UPDATE music_room_member SET submitted_at = clock_timestamp()
		WHERE room_id = $1::uuid AND account_id = $2::uuid
		AND (submitted_at IS NULL OR submitted_at <= clock_timestamp() - $3::bigint * interval '1 millisecond')`,
		r.id, account, cooldown.Milliseconds())
	if err == nil && updated.RowsAffected() == 0 {
		return roommodel.ErrCooldown
	}
	return err
}

func (r *partyRoomTx) InsertItem(ctx context.Context, item, track, name string, author models.UserID, position int64) error {
	return r.change(ctx, models.ErrTrackNotFound, `INSERT INTO music_room_queue (room_id, id, track_id, added_by, position, added_by_account_id)
		SELECT $1::uuid, $2::uuid, t.id, $4, $5, $6::uuid FROM track t
		WHERE t.id = $3::uuid AND t.status = 'published'`, r.id, item, track, name, position, author)
}

func (r *partyRoomTx) RemoveQueued(ctx context.Context, item string, author *models.UserID) error {
	return r.change(ctx, roommodel.ErrItem, `UPDATE music_room_queue SET state = 'removed'
		WHERE room_id = $1::uuid AND id = $2::uuid AND state = 'queued'
		AND ($3::uuid IS NULL OR added_by_account_id = $3::uuid)`, r.id, item, author)
}

func (r *partyRoomTx) Reorder(ctx context.Context, order []string) error {
	return r.change(ctx, nil, `WITH positions AS (
		SELECT position, row_number() OVER (ORDER BY position) AS rank
		FROM music_room_queue WHERE room_id = $1::uuid AND id::text = ANY($2::text[])
	)
	UPDATE music_room_queue AS item SET position = positions.position
	FROM unnest($2::text[]) WITH ORDINALITY AS desired(id, rank)
	JOIN positions USING (rank)
	WHERE item.room_id = $1::uuid AND item.id = desired.id::uuid`, r.id, order)
}

func (r *partyRoomTx) LatestItem(ctx context.Context, state roommodel.ItemState) (string, error) {
	var item string
	err := r.tx.QueryRow(ctx, `SELECT q.id::text FROM music_room_queue q
		JOIN track t ON t.id = q.track_id AND t.status = 'published'
		WHERE q.room_id = $1::uuid AND q.state = $2
		ORDER BY q.position DESC LIMIT 1`, r.id, state).Scan(&item)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return item, err
}

func (r *partyRoomTx) Advance(ctx context.Context) (bool, error) {
	if _, err := r.tx.Exec(ctx, `UPDATE music_room_queue SET state = 'played',
		position = (SELECT revision + 1 FROM music_room WHERE id = $1::uuid)
		WHERE room_id = $1::uuid AND state = 'current'`, r.id); err != nil {
		return false, err
	}
	next, err := r.tx.Exec(ctx, `UPDATE music_room_queue SET state = 'current' WHERE room_id = $1::uuid AND id = (
		SELECT q.id FROM music_room_queue q JOIN track t ON t.id = q.track_id AND t.status = 'published'
		WHERE q.room_id = $1::uuid AND q.state = 'queued' ORDER BY q.position LIMIT 1)`, r.id)
	return next.RowsAffected() != 0, err
}

func (r *partyRoomTx) Replay(ctx context.Context, previous string) error {
	if _, err := r.tx.Exec(ctx, `UPDATE music_room_queue SET state = 'queued',
		position = COALESCE((SELECT min(position) FROM music_room_queue
			WHERE room_id = $1::uuid AND state = 'queued'), 0) - 1
		WHERE room_id = $1::uuid AND state = 'current'`, r.id); err != nil {
		return err
	}
	_, err := r.tx.Exec(ctx, `UPDATE music_room_queue SET state = 'current'
		WHERE room_id = $1::uuid AND id = $2::uuid`, r.id, previous)
	return err
}

func (r *partyRoomTx) RenewLease(ctx context.Context, lease string, duration time.Duration, playing bool, position int64) error {
	_, err := r.tx.Exec(ctx, `UPDATE music_room SET playing = $3, lease_id = $2::uuid,
		lease_until = clock_timestamp() + $5::bigint * interval '1 millisecond',
		playback_position_ms = $4, playback_updated_at = clock_timestamp() WHERE id = $1::uuid`,
		r.id, lease, playing, position, duration.Milliseconds())
	return err
}

func (r *partyRoomTx) SetPlayback(ctx context.Context, playing bool, position int64) error {
	_, err := r.tx.Exec(ctx, `UPDATE music_room SET playing = $2, revision = revision + 1,
		playback_position_ms = $3, playback_updated_at = clock_timestamp() WHERE id = $1::uuid`, r.id, playing, position)
	return err
}
