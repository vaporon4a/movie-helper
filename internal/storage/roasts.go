package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vaporon4a/movie-helper/internal/aiwork"
	"github.com/vaporon4a/movie-helper/internal/clubreminder"
	"github.com/vaporon4a/movie-helper/internal/feedback"
)

func (s *Store) SetRoastSchedule(ctx context.Context, chat int64, days int, clock string, now time.Time) error {
	if _, err := time.Parse("15:04", clock); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO roast_settings(chat_id,days,clock,effective) SELECT chat_id,?,?,? FROM chats WHERE chat_id=? AND active=1 AND zone<>''
 ON CONFLICT(chat_id) DO UPDATE SET days=excluded.days,clock=excluded.clock,effective=CASE WHEN days<>excluded.days OR clock<>excluded.clock THEN excluded.effective ELSE effective END`, days, clock, now.Unix(), chat)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("chat inactive or timezone missing")
	}
	return err
}
func (s *Store) RoastSchedules(ctx context.Context) ([]clubreminder.RoastSchedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.chat_id,r.days,r.clock,r.effective,c.zone,coalesce(m.enabled,0),coalesce(m.weekday,0),coalesce(m.ordinal,0),coalesce(m.clock,''),coalesce(m.effective_at,0) FROM roast_settings r JOIN chats c USING(chat_id) LEFT JOIN club_reminder_settings m USING(chat_id) WHERE r.days<>0 AND c.active=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []clubreminder.RoastSchedule
	for rows.Next() {
		var v clubreminder.RoastSchedule
		if err = rows.Scan(&v.ChatID, &v.Days, &v.Clock, &v.Effective, &v.Zone, &v.Meeting.Enabled, &v.Meeting.Weekday, &v.Meeting.Ordinal, &v.Meeting.Clock, &v.Meeting.Effective); err != nil {
			return nil, err
		}
		v.Meeting.Zone = v.Zone
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) ClaimRoast(ctx context.Context, v clubreminder.RoastSchedule, day string, now time.Time) (int64, string, error) {
	var id int64
	var body string
	err := s.db.QueryRowContext(ctx, `UPDATE roast_posts SET day=?,state='sending' WHERE id=(
 SELECT p.id FROM roast_posts p JOIN roast_settings r USING(chat_id) JOIN chats c USING(chat_id)
 WHERE p.chat_id=? AND c.active=1 AND c.zone=? AND r.days=? AND r.clock=? AND r.effective=?
 AND ((p.day=? AND p.state='retry' AND retry_at<=?) OR
 (p.state='ready' AND NOT EXISTS(SELECT 1 FROM roast_posts d WHERE d.chat_id=p.chat_id AND d.day=?)))
 ORDER BY p.id LIMIT 1) RETURNING id,body`, day, v.ChatID, v.Zone, v.Days, v.Clock, v.Effective, day, now.Unix(), day).Scan(&id, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return id, body, err
}
func (s *Store) FinishRoast(ctx context.Context, id int64, state string, message int, now, retry time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE roast_posts SET state=?,message_id=NULLIF(?,0),sent_at=?,retry_at=? WHERE id=? AND state='sending'`, state, message, now.Unix(), retry.Unix(), id)
	return err
}
func seedRoasts(ctx context.Context, tx *sql.Tx, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT chat_id FROM roast_settings r JOIN chats USING(chat_id) WHERE days>0 AND active=1 AND (SELECT count(*) FROM roast_posts p WHERE p.chat_id=r.chat_id AND state='ready')<5`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var chats []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return err
		}
		chats = append(chats, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, chat := range chats {
		if err = enqueueAIWorkTx(ctx, tx, aiwork.RoastRefill, chat, fmt.Sprintf("roast:%d", chat), 1, now); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) RoastHistory(ctx context.Context, chat int64) ([]clubreminder.Text, bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM roast_settings JOIN chats USING(chat_id) WHERE days>0 AND active=1 AND chat_id=?) AND (SELECT count(*) FROM roast_posts WHERE chat_id=? AND state='ready')<5`, chat, chat).Scan(&ok)
	if err != nil || !ok {
		return nil, false, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT format,body FROM roast_posts WHERE chat_id=? ORDER BY id DESC LIMIT 10", chat)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []clubreminder.Text
	for rows.Next() {
		var t clubreminder.Text
		if err = rows.Scan(&t.Tone, &t.Body); err != nil {
			return nil, false, err
		}
		out = append(out, t)
	}
	return out, true, rows.Err()
}
func (s *Store) SaveRoast(ctx context.Context, chat int64, t clubreminder.Text, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO roast_posts(chat_id,format,body,provider,policy,created_at)
 SELECT chat_id,?,?,?,'roast-v1',? FROM roast_settings JOIN chats USING(chat_id) WHERE chat_id=? AND active=1 AND days>0 AND (SELECT count(*) FROM roast_posts WHERE chat_id=? AND state='ready')<5`, t.Tone, t.Body, t.Provider, now.Unix(), chat, chat)
	return err
}
func storeRoastReaction(ctx context.Context, tx *sql.Tx, e feedback.Event) (bool, error) {
	before, err := encodeReactions(e.Before)
	if err != nil {
		return false, err
	}
	after, err := encodeReactions(e.After)
	if err != nil {
		return false, err
	}
	r, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO roast_reactions SELECT ?,id,?,?,?,?,? FROM roast_posts WHERE chat_id=? AND message_id=? AND state='sent'`, e.UpdateID, e.OccurredAt, e.ReceivedAt.Unix(), e.Mode, before, after, e.ChatID, e.MessageID)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}
