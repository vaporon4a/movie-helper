package clubprofile

import (
	"strings"
	"testing"
	"time"
)

func TestNewFilmPollPublic(t *testing.T) {
	c := ProfileQuestions{History: &catalogHistory{}}
	q, err := c.InterestQuestion(t.Context(), Reference, -1, 1, time.Now())
	if err != nil || q.Anonymous {
		t.Fatalf("new film poll must be public: anonymous=%t err=%v", q.Anonymous, err)
	}
}

func TestPublicMultipleFinalCountsPeople(t *testing.T) {
	q := Question{Version: "club-question-v3", Topic: PostWatch, Aspect: "hooks", Intent: AspectResponse, Scale: "hooks-v1", Text: "Что зацепило?", Multiple: true, Options: []Option{{Key: "sound", Text: "Музыка", Substantive: true}, {Key: "visual", Text: "Картинка", Substantive: true}}}
	o := Observation{Question: q, Result: PollResult{PollID: "p", Counts: []int{4, 3}, Total: new(6), Closed: true, Source: SourceUpdate, ReceivedAt: time.Now()}}
	if e := q.Validate(); e != nil {
		t.Fatal("public multiple question rejected", e)
	}
	if got := o.Answers(); got != 6 {
		t.Fatalf("expected six voters, got %d", got)
	}
	o.Result.Counts = []int{7, 1}
	if o.Answers() != 0 {
		t.Fatal("accepted impossible final")
	}
}

func TestWeeklyOneFilmThreeResearchSlots(t *testing.T) {
	s := []Schedule{{ID: 1, Weekday: 1, Clock: "09:00", Enabled: true, Topic: Genre}, {ID: 2, Weekday: 1, Clock: "12:00", Enabled: true, Topic: Reference}, {ID: 3, Weekday: 3, Clock: "09:00", Enabled: true, Topic: Genre}, {ID: 4, Weekday: 3, Clock: "12:00", Enabled: true, Topic: Reference}}
	r := WeeklyRoles(s)
	if r[1] != "research" || r[2] != "ordinary" || r[3] != "research" || r[4] != "research" {
		t.Fatal("wrong schedule", r)
	}
}

func TestFrictionContradictionCountsSpecificChoice(t *testing.T) {
	in := statisticsFixture(t)
	q, e := MeetingPlan(1).QuestionFor(Frictions, "Она")
	if e != nil {
		t.Fatal(e)
	}
	p := statisticsPoll(t, 10, 1, q, []int{2, 0, 0, 0, 0, 2})
	p.Result.Total = new(3)
	in.Polls = []Poll{p}
	in.Ballots = []Ballot{{PollID: 10, UserID: 1, Choices: []int{0, 5}}, {PollID: 10, UserID: 2, Choices: []int{0}}, {PollID: 10, UserID: 3, Choices: []int{5}}}
	s := BuildStatistics(in, StatisticsPeriod{}, time.Unix(100, 0))
	if len(s.Claims) != 1 || !strings.Contains(s.Claims[0].Text, "Ничего не мешало — 1") {
		t.Fatalf("wrong treatment of mixed vote: %v", s.Claims)
	}
}

func TestGenreNoLongerAvailable(t *testing.T) {
	_, e := (ProfileQuestions{History: &catalogHistory{}}).InterestQuestion(t.Context(), Genre, -1, 1, time.Now())
	if e == nil {
		t.Fatal("retired poll still available")
	}
}

func TestPairedFindingUsesSameViewersAndCitesBothPolls(t *testing.T) {
	in := statisticsFixture(t)
	plan := MeetingPlan(0)
	q, e := plan.QuestionFor(Overall, "Она")
	if e != nil {
		t.Fatal(e)
	}
	a := statisticsPoll(t, 10, 1, q, []int{0, 0, 0, 4, 0, 0})
	q, e = plan.QuestionFor(Hooks, "Она")
	if e != nil {
		t.Fatal(e)
	}
	b := statisticsPoll(t, 11, 1, q, []int{3, 1, 0, 0, 0})
	in.Polls = []Poll{a, b}
	for u := int64(1); u <= 4; u++ {
		in.Ballots = append(in.Ballots, Ballot{PollID: 10, UserID: u, Choices: []int{3}})
	}
	for u := int64(2); u <= 5; u++ {
		idx := 0
		if u == 4 {
			idx = 1
		}
		in.Ballots = append(in.Ballots, Ballot{PollID: 11, UserID: u, Choices: []int{idx}})
	}
	snap := BuildStatistics(in, StatisticsPeriod{}, time.Unix(100, 0))
	text := snap.Claims[0].Text
	if !strings.Contains(text, "2 из 3") || !strings.Contains(text, "#10") || !strings.Contains(text, "#11") {
		t.Fatalf("missing paired denominator or sources: %s", text)
	}
}

func TestParticipationShowsSinglePollAndAccountsForLongNameList(t *testing.T) {
	voters := map[int64]pollParticipant{1: {name: "Мария", polls: 1}}
	if got := formatParticipants(1, voters); !strings.Contains(got, "Мария") {
		t.Fatal(got)
	}
	for i := int64(2); i <= 13; i++ {
		voters[i] = pollParticipant{name: "Саша", polls: 1}
	}
	if got := formatParticipants(1, voters); !strings.Contains(got, "и ещё 1") {
		t.Fatal(got)
	}
}
