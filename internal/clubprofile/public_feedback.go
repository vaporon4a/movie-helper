package clubprofile

import (
	"fmt"
	"slices"
)

const (
	QuestionV3        = "club-question-v3"
	CoverageV3        = "meeting-feedback-v1"
	Discussion Aspect = "discussion"
	Hooks      Aspect = "hooks"
	Frictions  Aspect = "frictions"
	Aftertaste Aspect = "aftertaste"
)

// MeetingPlan freezes one rotating question alongside two comparable scales.
func MeetingPlan(previous int) ReviewPlan {
	rotating := [...]Aspect{Hooks, Frictions, Aftertaste}
	return ReviewPlan{Version: CoverageV3, Targets: []Aspect{rotating[previous%len(rotating)], Discussion}, MinimumAnswers: 3, MaxQuestions: 3, MaxPerBatch: 1, MaxPerTarget: 1}
}

func (p ReviewPlan) validMeetingPlan() bool {
	return len(p.Targets) == 2 && slices.Contains([]Aspect{Hooks, Frictions, Aftertaste}, p.Targets[0]) && p.Targets[1] == Discussion && p.MaxQuestions == 3 && p.MaxPerBatch == 1 && p.MaxPerTarget == 1 && p.MinimumAnswers == 3
}

func meetingQuestion(a Aspect, title string, grounded []Question) (Question, error) {
	q := Question{Topic: PostWatch, Version: QuestionV3, Aspect: a, Intent: aspectIntent(a), Scale: string(a) + "-v1", Revoting: true, Source: "meeting_template"}
	var options []string
	switch a {
	case Overall:
		q.Text = "Стоило ли смотреть «%s»?"
		options = []string{"1 · Полное разочарование", "2 · Без клуба бросил(а) бы", "3 · На один раз", "4 · Рад(а), что посмотрел(а)", "5 · Хочется пересмотреть"}
	case Discussion:
		q.Text = "Каким получилось обсуждение фильма «%s»?"
		options = []string{"Поговорить было почти не о чем", "Хватило одного круга", "Разговор открыл новые детали", "Хотелось обсуждать ещё"}
	case Hooks, Frictions:
		q.Multiple = true
		q.Text = "Что вас зацепило в фильме «%s»?"
		options = []string{"Выбор героев", "Повороты сюжета", "Актёрская игра", "Визуальный стиль", "Музыка"}
		if a == Frictions {
			q.Text = "Что мешало получать удовольствие от фильма «%s»?"
			options = []string{"Затянутые сцены", "Поступки героев", "Предсказуемый сюжет", "Тяжёлое настроение", "Сложность повествования"}
		}
	case Aftertaste:
		q.Text = "С каким чувством вы вышли после фильма «%s»?"
		options = []string{"Хочется ещё подумать", "Тепло или вдохновение", "Светлая грусть", "Напряжение или тревога", "Равнодушие"}
	case Pace, Engagement, Characters, Visuals:
		fallthrough
	default:
		return Question{}, ErrInvalid
	}
	q.Text = fmt.Sprintf(q.Text, statisticsClip(title, 160))
	for i, v := range options {
		q.Options = append(q.Options, Option{Key: fmt.Sprintf("%s:%d", a, i+1), Text: v, Substantive: true})
	}
	if q.Multiple {
		useFilmDetails(&q, grounded)
	}
	switch a {
	case Overall, Aftertaste:
		q.Options = append(q.Options, Option{Key: "not_watched", Text: "Не смотрел(а)"})
	case Discussion:
		q.Options = append(q.Options, Option{Key: "absent", Text: "Не участвовал(а) в обсуждении"})
	case Hooks, Pace, Engagement, Characters, Visuals:
	// No extra option.
	case Frictions:
		q.Options = append(q.Options, Option{Key: "none", Text: "Ничего не мешало"})
	}
	return q, q.Validate()
}

func (q Question) validPublicQuestion() bool {
	if q.Measurement != nil || q.Anonymous {
		return false
	}
	if q.Topic == Reference {
		return q.Aspect == "" && q.Intent == Interest && q.Scale == "single-interest-v1" && !q.Multiple
	}
	if q.Topic != PostWatch || q.Intent != aspectIntent(q.Aspect) || q.Scale != string(q.Aspect)+"-v1" {
		return false
	}
	switch q.Aspect {
	case Overall:
		return !q.Multiple && orderedMeetingOptions(q, 5, "not_watched")
	case Discussion:
		return !q.Multiple && orderedMeetingOptions(q, 4, "absent")
	case Aftertaste:
		return !q.Multiple && orderedMeetingOptions(q, 5, "not_watched")
	case Hooks, Frictions:
		return q.Multiple
	case Pace, Engagement, Characters, Visuals:
		fallthrough
	default:
		return false
	}
}
func orderedMeetingOptions(q Question, n int, skip string) bool {
	if len(q.Options) != n+1 || q.Options[n].Key != skip || q.Options[n].Substantive {
		return false
	}
	for i, o := range q.Options[:n] {
		if !o.Substantive || o.Key != fmt.Sprintf("%s:%d", q.Aspect, i+1) {
			return false
		}
	}
	return true
}

func useFilmDetails(q *Question, grounded []Question) {
	var details []Option
	for _, g := range grounded {
		if g.Measurement == nil {
			continue
		}
		label := g.Measurement.Context
		if label == "" || len([]rune(label)) > 100 {
			label = ResearchFamilyLabel(g.Measurement.FamilyID)
		}
		details = append(details, Option{Key: g.Measurement.TargetID, Text: label, Substantive: true})
	}
	if len(details) >= 2 {
		q.Options = details
		q.Source = "film_research"
	}
}
