package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/vaporon4a/movie-helper/internal/clubprofile"
)

// Keep a withdrawal tombstone so a delayed delivery cannot restore an earlier vote.
func (s *Store) SaveFilmBallot(ctx context.Context, poll string, update, user int64, name string, choices []int, allowed map[int64]bool) error {
	if user <= 0 || update <= 0 || poll == "" {
		return clubprofile.ErrInvalid
	}
	return s.transaction(ctx, nil, func(tx *sql.Tx) error {
		id, chat, q, err := publicBallotPoll(ctx, tx, poll, allowed)
		if err != nil || q == nil {
			return err
		}
		data, err := encodeBallot(*q, choices)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO club_public_ballots(poll_id,user_id,update_id,choices) VALUES(?,?,?,?)
 ON CONFLICT(poll_id,user_id) DO UPDATE SET update_id=excluded.update_id,choices=excluded.choices WHERE excluded.update_id>club_public_ballots.update_id`, id, user, update, string(data))
		if err != nil || len(choices) == 0 {
			return err
		}
		return saveBallotName(ctx, tx, result, chat, user, name)
	})
}

func publicBallotPoll(ctx context.Context, tx *sql.Tx, poll string, allowed map[int64]bool) (int64, int64, *clubprofile.Question, error) {
	var id, chat int64
	var raw string
	err := tx.QueryRowContext(ctx, "SELECT id,chat_id,question_json FROM club_profile_polls WHERE telegram_poll_id=? AND state IN ('open','closing','completed')", poll).Scan(&id, &chat, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil, nil
	}
	if err != nil {
		return 0, 0, nil, err
	}
	if !allowed[chat] {
		return 0, 0, nil, nil
	}
	var q clubprofile.Question
	if err = json.Unmarshal([]byte(raw), &q); err != nil {
		return 0, 0, nil, err
	}
	if q.Version != clubprofile.QuestionV3 || q.Anonymous {
		return 0, 0, nil, nil
	}
	return id, chat, &q, nil
}

func saveBallotName(ctx context.Context, tx *sql.Tx, result sql.Result, chat, user int64, name string) error {
	changed, err := result.RowsAffected()
	if err != nil || changed == 0 {
		return err
	}
	runes := []rune(strings.Join(strings.Fields(name), " "))
	if len(runes) == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO club_digest_names(chat_id,user_id,display_name) VALUES(?,?,?)
 ON CONFLICT(chat_id,user_id) DO UPDATE SET display_name=excluded.display_name`, chat, user, string(runes[:min(40, len(runes))]))
	return err
}

func encodeBallot(q clubprofile.Question, choices []int) ([]byte, error) {
	if !q.Multiple && len(choices) > 1 {
		return nil, clubprofile.ErrInvalid
	}
	selected := append([]int{}, choices...)
	slices.Sort(selected)
	for i, v := range selected {
		if v < 0 || v >= len(q.Options) || (i > 0 && selected[i-1] == v) {
			return nil, clubprofile.ErrInvalid
		}
	}
	return json.Marshal(selected)
}
