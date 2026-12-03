package storage

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vaporon4a/movie-helper/internal/clubprofile"
)

func TestBallotRevoteWithdrawalAndReplay(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	must(t, s.EnsureChat(ctx, -1))
	q, err := clubprofile.MeetingPlan(0).QuestionFor(clubprofile.Hooks, "Она")
	must(t, err)
	id, err := s.PlanProfilePoll(ctx, nil, clubprofile.Poll{ChatID: -1, Question: q, SlotAt: testNow, Duration: time.Hour})
	must(t, err)
	_, err = s.ClaimProfilePoll(ctx, id, clubprofile.Planned, clubprofile.Creating)
	must(t, err)
	must(t, s.OpenProfilePoll(ctx, id, "p", 450, testNow))
	for _, v := range []struct {
		seq     int64
		choices []int
	}{{10, []int{1, 2}}, {11, []int{0}}, {12, nil}, {11, []int{0}}} {
		must(t, s.SaveFilmBallot(ctx, "p", v.seq, 7, "Олег", v.choices, map[int64]bool{-1: true}, clubprofile.BallotTiming{}))
	}
	var seq int
	var choices string
	must(t, s.db.QueryRowContext(ctx, "SELECT update_id,choices FROM club_public_ballots WHERE poll_id=? AND user_id=7", id).Scan(&seq, &choices))
	if seq != 12 || choices != "[]" {
		t.Fatalf("withdrawal lost: %d %s", seq, choices)
	}
	must(t, s.SaveFilmBallot(ctx, "p", 13, 9, "Илья", []int{1}, map[int64]bool{-2: true}, clubprofile.BallotTiming{}))
	timing := clubprofile.BallotTiming{Received: testNow.Unix() + 90, ContinuousSince: testNow.Unix() - 60}
	for i, choices := range [][]int{{1}, {2}, nil, {0}} {
		timing.Received += 10
		must(t, s.SaveFilmBallot(ctx, "p", int64(20+i), 8, "Имя", choices, map[int64]bool{-1: true}, timing))
		var delay *int64
		must(t, s.db.QueryRowContext(ctx, "SELECT first_delay_s FROM club_public_ballots WHERE poll_id=? AND user_id=8", id).Scan(&delay))
		expected := []int64{100, 100, -1, 130}[i]
		if expected < 0 && delay != nil || expected >= 0 && (delay == nil || *delay != expected) {
			t.Fatalf("bad first response for step %d", i)
		}
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM club_public_ballots WHERE poll_id=?", id).Scan(&n))
	if n != 2 {
		t.Fatal("cross-chat write")
	}
}

func TestDigestNamesAllVotersWithCompleteParticipation(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	must(t, s.EnsureChat(ctx, -1))
	q := clubprofile.Question{Version: clubprofile.QuestionV3, Topic: clubprofile.Reference, Intent: clubprofile.Interest, Text: "Какой фильм?", Scale: "single-interest-v1", Options: []clubprofile.Option{{Key: "a", Text: "Она", Substantive: true}, {Key: "b", Text: "Матрица", Substantive: true}}}
	for i := range 2 {
		pid := fmt.Sprint(i)
		id, e := s.PlanProfilePoll(ctx, new(int64(100+i)), clubprofile.Poll{ChatID: -1, Question: q, SlotAt: testNow, Duration: time.Hour})
		must(t, e)
		_, e = s.ClaimProfilePoll(ctx, id, clubprofile.Planned, clubprofile.Creating)
		must(t, e)
		must(t, s.OpenProfilePoll(ctx, id, pid, 42+i, testNow))
		for u := int64(1); u <= 3; u++ {
			timing := clubprofile.BallotTiming{Received: testNow.Unix() + u*60, ContinuousSince: testNow.Unix() - 50}
			if i == 1 && u == 2 {
				timing.ContinuousSince = timing.Received
			}
			must(t, s.SaveFilmBallot(ctx, pid, u, u, []string{"", "Маша", "  Олег\n", "Илья"}[u], []int{0}, map[int64]bool{-1: true}, timing))
		}
		_, e = s.CompleteProfilePoll(ctx, clubprofile.PollResult{PollID: pid, Counts: []int{3, 0}, Total: new(3), Closed: true, Source: clubprofile.SourceStop, ReceivedAt: testNow.Add(time.Hour)})
		must(t, e)
	}
	must(t, s.SaveFilmBallot(ctx, "0", 1, 2, "Устаревшее имя", []int{1}, map[int64]bool{-1: true}, clubprofile.BallotTiming{}))
	render := func() string {
		in, e := s.StatisticsInput(ctx, -1)
		must(t, e)
		for _, b := range in.Ballots {
			if (b.PollID == in.Polls[0].ID) != (b.FirstDelaySeconds != nil) {
				t.Fatalf("lost timing must exclude that whole poll: %+v", b)
			}
		}
		snap := clubprofile.BuildStatistics(in, clubprofile.StatisticsPeriod{Start: testNow, End: testNow.Add(24 * time.Hour)}, testNow.Add(2*time.Hour))
		return clubprofile.RenderStatisticsDigest(snap)
	}
	if got := render(); !strings.Contains(got, "🥇 Маша — 2 из 2 · обычно за 1 мин") || strings.Contains(got, "Устаревшее имя") {
		t.Fatalf("missing automatic participant names: %s", got)
	}
	must(t, s.SaveFilmBallot(ctx, "1", 5, 2, "Олег", nil, map[int64]bool{-1: true}, clubprofile.BallotTiming{}))
	if strings.Contains(render(), "Маша") {
		t.Fatal("named streak despite incomplete ballots")
	}
}
