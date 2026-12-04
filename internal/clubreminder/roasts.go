package clubreminder

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/vaporon4a/movie-helper/internal/daily"
)

type RoastSchedule struct {
	ChatID, Effective int64
	Days              int
	Clock, Zone       string
	Meeting           Settings
}

func (s RoastSchedule) DueDay(now time.Time) string {
	loc, err := time.LoadLocation(s.Zone)
	if err != nil || s.Zone == "" {
		return ""
	}
	local := now.In(loc)
	if s.Days&(1<<local.Weekday()) == 0 {
		return ""
	}
	clock, err := time.Parse("15:04", s.Clock)
	if err != nil {
		return ""
	}
	at := localClock(local, clock.Hour(), clock.Minute())
	if at.Unix() <= s.Effective || now.Before(at) || !now.Before(at.Add(time.Hour)) {
		return ""
	}
	day := local.Format(time.DateOnly)
	if s.Meeting.Enabled {
		slots, err := Slots(s.Meeting, now)
		if err != nil {
			return ""
		}
		for _, slot := range slots {
			if slot.At.Unix() > s.Meeting.Effective && slot.At.Format(time.DateOnly) == day {
				return ""
			}
		}
	}
	return day
}

type RoastStore interface {
	RoastSchedules(context.Context) ([]RoastSchedule, error)
	ClaimRoast(context.Context, RoastSchedule, string, time.Time) (int64, string, error)
	FinishRoast(context.Context, int64, string, int, time.Time, time.Time) error
}
type RoastPublisher struct {
	Store   RoastStore
	Sender  Sender
	Allowed map[int64]bool
	Log     *slog.Logger
}

func (p RoastPublisher) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := p.tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			p.Log.Error("roast scheduling failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (p RoastPublisher) tick(ctx context.Context, now time.Time) error {
	schedules, err := p.Store.RoastSchedules(ctx)
	if err != nil {
		return err
	}
	for _, s := range schedules {
		if !p.Allowed[s.ChatID] {
			continue
		}
		day := s.DueDay(now)
		if day == "" {
			continue
		}
		if err = p.publish(ctx, s, day, now); err != nil {
			p.Log.Error("roast delivery failed", "chat_id", s.ChatID)
		}
	}
	return nil
}
func (p RoastPublisher) publish(ctx context.Context, s RoastSchedule, day string, now time.Time) error {
	id, body, err := p.Store.ClaimRoast(ctx, s, day, now)
	if err != nil || id == 0 {
		return err
	}
	attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
	msg, err := p.Sender.SendReminder(attempt, s.ChatID, "🎬 Разнос киноклуба\n\n"+body)
	cancel()
	state := "sent"
	var retry time.Time
	if err != nil {
		state = "unknown"
		if problem, ok := errors.AsType[*daily.SendError](err); ok {
			switch problem.Kind {
			case "permanent", "forbidden":
				state = "failed"
			case "retry":
				state = "retry"
				retry = time.Now().Add(max(problem.After, time.Minute))
			}
		}
	}
	persist, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	return p.Store.FinishRoast(persist, id, state, msg, time.Now(), retry)
}
