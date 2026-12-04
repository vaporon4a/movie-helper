package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/vaporon4a/movie-helper/internal/clubreminder"
	"github.com/vaporon4a/movie-helper/internal/feedback"
)

func TestRoastBufferScheduleAndFeedback(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 5, 11, 30, 0, 0, time.UTC)
	must(t, s.EnsureChat(ctx, -1))
	must(t, s.SetZone(ctx, 1, -1, "Asia/Novosibirsk", now.Add(-time.Hour)))
	must(t, s.SetRoastSchedule(ctx, -1, 84, "18:30", now.Add(-time.Hour)))
	must(t, s.SeedAIWork(ctx, now))
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM ai_work WHERE kind='roast_refill' AND priority<20").Scan(&n))
	if n != 1 {
		t.Fatal(n)
	}
	for i := range 6 {
		must(t, s.SaveRoast(ctx, -1, clubreminder.Text{Tone: "roast", Body: fmt.Sprint(i), Provider: "groq"}, now))
	}
	_, needed, err := s.RoastHistory(ctx, -1)
	must(t, err)
	if needed {
		t.Fatal("full buffer requested refill")
	}
	sc, err := s.RoastSchedules(ctx)
	must(t, err)
	day := sc[0].DueDay(now)
	if day != "2026-12-05" || sc[0].DueDay(now.AddDate(0, 0, 1)) != "" {
		t.Fatal("wrong local day")
	}
	id, _, err := s.ClaimRoast(ctx, sc[0], day, now)
	must(t, err)
	if id == 0 {
		t.Fatal("no publication")
	}
	must(t, s.FinishRoast(ctx, id, "sent", 123, now, time.Time{}))
	other, _, err := s.ClaimRoast(ctx, sc[0], day, now)
	must(t, err)
	if other != 0 {
		t.Fatal("duplicate")
	}
	event := feedback.Event{ChatID: -1, MessageID: 123, UpdateID: 7, Mode: feedback.Delta, OccurredAt: now.Unix(), ReceivedAt: now, After: []feedback.Reaction{{Type: feedback.Emoji, Value: "😂", Count: 1}}}
	for _, want := range []bool{true, false} {
		got, e := s.RecordFeedback(ctx, event)
		must(t, e)
		if got != want {
			t.Fatal(got)
		}
	}
	must(t, s.SetRoastSchedule(ctx, -1, 127, "18:30", now))
	must(t, s.SetClubSchedule(ctx, 2, -1, 5, 2, "19:00", now))
	sc, err = s.RoastSchedules(ctx)
	must(t, err)
	if sc[0].DueDay(now.AddDate(0, 0, 1)) == "" || sc[0].DueDay(time.Date(2026, 12, 21, 11, 30, 0, 0, time.UTC)) != "" {
		t.Fatal("daily or meeting collision")
	}
}
