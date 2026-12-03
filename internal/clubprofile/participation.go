package clubprofile

import (
	"fmt"
	"slices"
	"strings"
)

type Ballot struct {
	PollID, UserID int64
	Name           string
	Choices        []int
}

func completeBallots(p Poll, ballots []Ballot) bool {
	if !validStatisticsPoll(p) || len(ballots) != *p.Result.Total {
		return false
	}
	counts := make([]int, len(p.Question.Options))
	for _, b := range ballots {
		for _, i := range b.Choices {
			if i < 0 || i >= len(counts) {
				return false
			}
			counts[i]++
		}
	}
	return slices.Equal(counts, p.Result.Counts)
}

type pollParticipant struct {
	name  string
	polls int
}

func participationText(in StatisticsInput, period StatisticsPeriod) string {
	byPoll := groupBallots(in.Ballots)
	people := map[int64]pollParticipant{}
	n := 0
	for _, p := range in.Polls {
		if p.Question.Version != QuestionV3 || p.State != Completed || !period.Contains(p.ClosesAt) {
			continue
		}
		votes := byPoll[p.ID]
		if !completeBallots(p, votes) {
			return ""
		}
		n++
		for _, b := range votes {
			v := people[b.UserID]
			v.polls++
			v.name = b.Name
			people[b.UserID] = v
		}
	}
	return formatParticipants(n, people)
}
func formatParticipants(n int, people map[int64]pollParticipant) string {
	if n == 0 || len(people) == 0 {
		return ""
	}
	text := fmt.Sprintf("🎟 В открытых киноопросах участвовали: %d. Опросов: %d.", len(people), n)
	names := []string{}
	for _, v := range people {
		if v.name != "" && v.polls == n {
			names = append(names, v.name)
		}
	}
	if len(names) == 0 {
		return text
	}
	slices.Sort(names)
	label := "Во всех поучаствовали"
	if n == 1 {
		label = "Проголосовали"
	}
	const limit = 12
	list := strings.Join(names[:min(limit, len(names))], ", ")
	if len(names) > limit {
		list += fmt.Sprintf(" и ещё %d", len(names)-limit)
	}
	return text + " " + label + ": " + list + "."
}
func groupBallots(ballots []Ballot) map[int64][]Ballot {
	out := map[int64][]Ballot{}
	for _, b := range ballots {
		if len(b.Choices) > 0 {
			out[b.PollID] = append(out[b.PollID], b)
		}
	}
	return out
}

func meetingClaims(in StatisticsInput, out map[int64]StatisticsClaim) {
	watches := map[int64]WatchEvent{}
	for _, w := range in.Watches {
		watches[w.ID] = w
	}
	sessions := map[int64]int64{}
	for _, s := range in.Sessions {
		sessions[s.ID] = s.WatchID
	}
	byPoll := groupBallots(in.Ballots)
	positive := positiveBallots(in.Polls, byPoll)
	for _, p := range in.Polls {
		w, ok := watches[sessions[p.SessionID]]
		if !ok || p.Question.Version != QuestionV3 || !validStatisticsPoll(p) {
			continue
		}
		n := (Observation{Question: p.Question, Result: *p.Result}).Answers()
		if n < 3 {
			continue
		}
		body := meetingSummary(p, n) + frictionNone(p, byPoll[p.ID])
		if p.Question.Aspect == Hooks && completeBallots(p, byPoll[p.ID]) {
			body += pairedHook(p, positive[p.SessionID], byPoll[p.ID])
		}
		out[p.ID] = makeStatisticsClaim(p, w.TMDBID, w.Revision, 3, "🎞 "+statisticsClip(w.Film.Label(), 90)+"\n"+body)
	}
}
func meetingSummary(p Poll, n int) string {
	c := p.Result.Counts
	if p.Question.Aspect == Overall {
		return fmt.Sprintf("Стоил просмотра — %d из %d оценивших.", c[3]+c[4], n)
	}
	if p.Question.Aspect == Discussion {
		return fmt.Sprintf("Обсуждение увлекло — %d из %d оценивших разговор.", c[2]+c[3], n)
	}
	return p.Question.Text + "\n" + statisticsDistribution(p) + fmt.Sprintf(" Ответивших: %d.", n)
}

type positiveGroup struct {
	pollID int64
	voters map[int64]bool
}

func pairedHook(p Poll, positive positiveGroup, ballots []Ballot) string {
	counts := make([]int, len(p.Question.Options))
	n := 0
	for _, b := range ballots {
		if positive.voters[b.UserID] {
			n++
			for _, i := range b.Choices {
				counts[i]++
			}
		}
	}
	if n < 3 {
		return ""
	}
	most := slices.Max(counts)
	idx := slices.Index(counts, most)
	return fmt.Sprintf("\nСреди высоко оценивших фильм и ответивших здесь %d из %d отметили «%s» (опросы #%d и #%d).", most, n, p.Question.Options[idx].Text, positive.pollID, p.ID)
}

func positiveBallots(polls []Poll, byPoll map[int64][]Ballot) map[int64]positiveGroup {
	positive := map[int64]positiveGroup{}
	for _, p := range polls {
		if p.Question.Version != QuestionV3 || p.Question.Aspect != Overall || !completeBallots(p, byPoll[p.ID]) {
			continue
		}
		voters := map[int64]bool{}
		for _, b := range byPoll[p.ID] {
			if len(b.Choices) == 1 && (b.Choices[0] == 3 || b.Choices[0] == 4) {
				voters[b.UserID] = true
			}
		}
		positive[p.SessionID] = positiveGroup{p.ID, voters}
	}
	return positive
}

// A mixed "none" plus complaints ballot contributes only to the explicit complaints.
func frictionNone(p Poll, ballots []Ballot) string {
	if p.Question.Aspect != Frictions || !completeBallots(p, ballots) {
		return ""
	}
	n := 0
	for _, b := range ballots {
		if len(b.Choices) == 1 && p.Question.Options[b.Choices[0]].Key == "none" {
			n++
		}
	}
	return fmt.Sprintf(" Ничего не мешало — %d.", n)
}
