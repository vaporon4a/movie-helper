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
func (s *Store) SaveFilmBallot(ctx context.Context, poll string, update, user int64, name string, choices []int, allowed map[int64]bool, timing clubprofile.BallotTiming) error {
	if user <= 0 || update <= 0 || poll == "" {
		return clubprofile.ErrInvalid
	}
	return s.transaction(ctx, nil, func(tx *sql.Tx) error {
		p, err := publicBallotPoll(ctx, tx, poll, allowed)
		if err != nil || p == nil {
			return err
		}
		data, err := encodeBallot(p.question, choices)
		if err != nil {
			return err
		}
		delay := timing.FirstDelay(p.opened, p.closes)
		result, err := tx.ExecContext(ctx, `INSERT INTO club_public_ballots(poll_id,user_id,update_id,choices,first_delay_s,timing_lost)
 VALUES(?,?,?,?,CASE WHEN ?='[]' THEN NULL ELSE ? END,?)
 ON CONFLICT(poll_id,user_id) DO UPDATE SET update_id=excluded.update_id,choices=excluded.choices,
 first_delay_s=CASE WHEN excluded.choices='[]' OR club_public_ballots.choices='[]' THEN excluded.first_delay_s ELSE club_public_ballots.first_delay_s END,
 timing_lost=MAX(club_public_ballots.timing_lost,excluded.timing_lost)
 WHERE excluded.update_id>club_public_ballots.update_id`, p.id, user, update, string(data), string(data), delay, delay == nil)
		if err != nil || len(choices) == 0 {
			return err
		}
		return saveBallotName(ctx, tx, result, p.chat, user, name)
	})
}

type ballotPoll struct {
	id, chat, opened, closes int64
	question                 clubprofile.Question
}

func publicBallotPoll(ctx context.Context, tx *sql.Tx, poll string, allowed map[int64]bool) (*ballotPoll, error) {
	var p ballotPoll
	var raw string
	err := tx.QueryRowContext(ctx, "SELECT id,chat_id,opened_at,closes_at,question_json FROM club_profile_polls WHERE telegram_poll_id=? AND state IN ('open','closing','completed')", poll).Scan(&p.id, &p.chat, &p.opened, &p.closes, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !allowed[p.chat] {
		return nil, nil
	}
	if err = json.Unmarshal([]byte(raw), &p.question); err != nil {
		return nil, err
	}
	if p.question.Version != clubprofile.QuestionV3 || p.question.Anonymous {
		return nil, nil
	}
	return &p, nil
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
