package clubprofile

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func (q Question) Validate() error {
	if err := q.validateShape(); err != nil {
		return err
	}
	switch q.Version {
	case QuestionV3:
		if !q.validPublicQuestion() {
			return ErrInvalid
		}
		return nil
	case QuestionV1:
		if q.Measurement != nil {
			return ErrInvalid
		}
		return nil
	case QuestionV2:
		return q.validateMeasurement(true)
	default:
		return ErrInvalid
	}
}

func (q Question) validateShape() error {
	if !q.Topic.Valid() || q.Intent == "" || q.Version == "" || q.Scale == "" || (q.Version != QuestionV3 && (!q.Anonymous || q.Multiple)) {
		return ErrInvalid
	}
	if strings.TrimSpace(q.Text) == "" || utf8.RuneCountInString(q.Text) > 300 || len(q.Options) < 2 || len(q.Options) > 12 {
		return ErrInvalid
	}
	keys := make(map[string]bool, len(q.Options))
	for _, option := range q.Options {
		if option.Key == "" || keys[option.Key] || strings.TrimSpace(option.Text) == "" || utf8.RuneCountInString(option.Text) > 100 {
			return ErrInvalid
		}
		keys[option.Key] = true
	}
	return nil
}

// ValidateFinal rejects absent and inconsistent snapshots rather than inventing zero votes.
func (r PollResult) ValidateFinal(q Question, pollID string) error {
	if q.Version == QuestionV2 || q.Version == QuestionV3 {
		if err := q.Validate(); err != nil {
			return err
		}
	}
	if !r.Closed || r.PollID == "" || r.PollID != pollID || r.Total == nil || *r.Total < 0 || len(r.Counts) != len(q.Options) || r.ReceivedAt.IsZero() {
		return ErrInvalid
	}
	if r.Source != SourceUpdate && r.Source != SourceStop {
		return ErrInvalid
	}
	return r.validateCounts(q.Multiple)
}
func (r PollResult) validateCounts(multiple bool) error {
	total := 0
	for _, count := range r.Counts {
		if count < 0 || count > *r.Total || (!multiple && total > *r.Total-count) {
			return fmt.Errorf("poll totals inconsistent: %w", ErrInvalid)
		}
		total += count
	}
	if (!multiple && total != *r.Total) || (multiple && total < *r.Total) {
		return ErrInvalid
	}
	return nil
}

func (o Observation) Answers() int {
	if o.Result.ValidateFinal(o.Question, o.Result.PollID) != nil {
		return 0
	}
	if o.Question.Multiple {
		return *o.Result.Total
	}
	n := 0
	for i, option := range o.Question.Options {
		if option.Substantive {
			n += o.Result.Counts[i]
		}
	}
	return n
}
