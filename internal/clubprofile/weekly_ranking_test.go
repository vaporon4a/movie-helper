package clubprofile

import (
	"strings"
	"testing"
)

func TestWeeklyRankingUsesAttendanceThenMedian(t *testing.T) {
	people := map[int64]pollParticipant{
		1: {name: "Поздно", polls: 3, seconds: []int64{20, 600, 700}},
		2: {name: "Рано", polls: 3, seconds: []int64{120, 60, 86000}},
		3: {name: "Быстро", polls: 2, seconds: []int64{5, 7}},
		4: {name: "Один", polls: 1, seconds: []int64{1}},
	}
	got := formatParticipants(3, people)
	for _, s := range []string{"🥇 Рано", "🥈 Поздно", "🥉 Быстро", "2 мин"} {
		if !strings.Contains(got, s) {
			t.Fatal(got)
		}
	}
	if strings.Contains(got, "Один") {
		t.Fatal(got)
	}
	people[1] = pollParticipant{name: "Поздно", polls: 3}
	got = formatParticipants(3, people)
	if !strings.Contains(got, "🥇 Поздно, Рано") || !strings.Contains(got, "🥉 Быстро") {
		t.Fatal(got)
	}
}
