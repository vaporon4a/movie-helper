package clubprofile

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// BallotTiming is captured at the getUpdates response, before the handler queue.
type BallotTiming struct {
	Received, ContinuousSince int64 // Unix seconds
}

func (t BallotTiming) FirstDelay(opened, closes int64) *int64 {
	if t.ContinuousSince <= 0 || opened <= t.ContinuousSince || t.Received < opened || t.Received > closes {
		return nil
	}
	return new(t.Received - opened)
}

type rankingEntry struct {
	name   string
	polls  int
	median int64 // -1 when this attendance group cannot be compared by speed
}

func medianSeconds(values []int64) int64 {
	if len(values) == 0 {
		return -1
	}
	slices.Sort(values)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return values[mid]
	}
	return (values[mid-1] + values[mid]) / 2
}

func formatParticipants(n int, people map[int64]pollParticipant) string {
	if n == 0 || len(people) == 0 {
		return ""
	}
	entries := rankParticipants(people)
	var out strings.Builder
	fmt.Fprintf(&out, "🏆 Активность клуба · участников: %d · опросов: %d", len(people), n)
	medals := [...]string{"🥇", "🥈", "🥉"}
	for i := 0; i < min(len(entries), len(medals)); {
		j := i + 1
		for j < len(entries) && entries[j].polls == entries[i].polls && entries[j].median == entries[i].median {
			j++
		}
		fmt.Fprintf(&out, "\n%s %s — %d из %d", medals[i], rankNames(entries[i:j]), entries[i].polls, n)
		if sec := entries[i].median; sec >= 0 {
			if sec < 60 {
				fmt.Fprintf(&out, " · обычно за %d с", sec)
			} else {
				fmt.Fprintf(&out, " · обычно за %d мин", (sec+30)/60)
			}
		}
		i = j
	}
	return out.String()
}
func rankParticipants(people map[int64]pollParticipant) []rankingEntry {
	missing := map[int]bool{}
	entries := make([]rankingEntry, 0, len(people))
	for _, v := range people {
		m := medianSeconds(v.seconds)
		if m < 0 {
			missing[v.polls] = true
		}
		name := v.name
		if name == "" {
			name = "Участник клуба"
		}
		entries = append(entries, rankingEntry{name, v.polls, m})
	}
	for i, v := range entries {
		if missing[v.polls] {
			entries[i].median = -1
		}
	}
	slices.SortFunc(entries, func(a, b rankingEntry) int {
		return cmp.Or(cmp.Compare(b.polls, a.polls), cmp.Compare(a.median, b.median), cmp.Compare(a.name, b.name))
	})
	return entries
}

func rankNames(entries []rankingEntry) string {
	const limit = 12
	names := make([]string, 0, min(limit, len(entries)))
	for _, v := range entries[:min(limit, len(entries))] {
		names = append(names, v.name)
	}
	list := strings.Join(names, ", ")
	if len(entries) > limit {
		list += fmt.Sprintf(" и ещё %d", len(entries)-limit)
	}
	return list
}
