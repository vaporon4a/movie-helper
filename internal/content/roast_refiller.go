package content

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"time"
	"unicode"

	"github.com/vaporon4a/movie-helper/internal/ai"
	"github.com/vaporon4a/movie-helper/internal/aiwork"
	"github.com/vaporon4a/movie-helper/internal/clubreminder"
)

type RoastRefiller struct {
	Store interface {
		RoastHistory(context.Context, int64) ([]clubreminder.Text, bool, error)
		SaveRoast(context.Context, int64, clubreminder.Text, time.Time) error
	}
	Primary, Secondary ai.Generator
}

var roastFormats = []string{
	"Короткий панч. Одна-две строки, резкий поворот в последней фразе.",
	"Протокол суда. Сухая улика, абсурдное ходатайство и матерный приговор.",
	"Радиопереговоры из будущего. Несколько коротких реплик, связь обрывается на самом смешном.",
	"Производственная сводка. Серьёзный доклад о нелепом достижении киноклуба.",
	"Письмо от лица предмета. Пульт, диван или кнопка Play срывается и высказывает наболевшее.",
	"Трейлер катастрофы. Пафосный закадровый голос доводит бытовой выбор до абсурда.",
	"Развёрнутая тирада. Два-три абзаца злого стендапа с одной сквозной шуткой и ударной концовкой.",
}

func nextRoastFormat(history []clubreminder.Text) string {
	recent := map[string]bool{}
	for _, t := range history[:min(len(history), len(roastFormats)-1)] {
		recent[t.Tone] = true
	}
	var choices []string
	for _, f := range roastFormats {
		if !recent[f] {
			choices = append(choices, f)
		}
	}
	// #nosec G404 -- comic format selection is not security-sensitive.
	return choices[rand.IntN(len(choices))]
}
func validRoast(body string, history []clubreminder.Text) bool {
	if len(strings.Fields(body)) < 5 || len([]rune(body)) > 2000 || strings.ContainsAny(body, "@<>*`") || strings.Contains(body, "http") {
		return false
	}
	for _, r := range body {
		if unicode.Is(unicode.Han, r) || (unicode.IsControl(r) && r != '\n') {
			return false
		}
	}
	for _, t := range history {
		if clubreminder.Similar(body, t.Body) {
			return false
		}
	}
	return true
}
func (r RoastRefiller) Execute(ctx context.Context, w aiwork.Work, now time.Time) (aiwork.Outcome, error) {
	history, needed, err := r.Store.RoastHistory(ctx, w.ScopeID)
	if err != nil || !needed {
		return aiwork.Outcome{Done: true}, err
	}
	format := nextRoastFormat(history)
	instruction := "Напиши самостоятельный смешной разнос для русскоязычного киноклуба, который долго выбирает кино. Мат и жёсткий абсурд приветствуются. Шути над коллективной привычкой, без травли конкретных людей. Напиши только в следующей форме: " + format + " Придумай новую мишень шутки, образ и концовку. Можно закончить панчем. Не копируй прежние тексты. Без заголовка, иностранных вставок, ссылок, реальных имён или выдачи выдуманного за реальное событие. Верни JSON index=0, text=готовый текст, evidence пустая строка."
	var previous []string
	for _, old := range history {
		previous = append(previous, old.Body)
	}
	parts := []ai.Part{{Text: "Недавние выпуски для исключения повторов:\n" + strings.Join(previous, "\n---\n")}}
	wait := time.Hour
	for i, g := range []ai.Generator{r.Primary, r.Secondary} {
		if g == nil {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, 40*time.Second)
		result, e := g.Generate(attempt, instruction, parts)
		cancel()
		if e != nil {
			if retry, ok := errors.AsType[interface {
				error
				RetryAfter() time.Duration
			}](e); ok {
				wait = max(wait, retry.RetryAfter())
			}
			continue
		}
		body := strings.TrimSpace(result.Text)
		if result.Index == nil || *result.Index != 0 || result.Evidence != "" || !validRoast(body, history) {
			continue
		}
		err = r.Store.SaveRoast(ctx, w.ScopeID, clubreminder.Text{Tone: format, Body: body, Provider: providerNames[i]}, now)
		return aiwork.Outcome{After: time.Minute, Reason: "refill"}, err
	}
	return aiwork.Outcome{After: wait, Reason: "roast_deferred"}, nil
}
