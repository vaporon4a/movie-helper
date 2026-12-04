package telegram

import (
	"context"
	"strings"
	"time"
)

type RoastSettings interface {
	SetRoastSchedule(context.Context, int64, int, string, time.Time) error
}

const roastUsage = "🔥 Разнос киноклуба\n/roast three 18:30 — вт, чт, сб\n/roast daily 18:30 — каждый день\n/roast off — выключить\nВремя местное."

func (h *Handler) roastCommand(ctx context.Context, chat int64, args string) error {
	if !h.Allowed[chat] || h.Roasts == nil {
		return errResponseSent
	}
	f := strings.Fields(args)
	days := 0
	clock := "18:30"
	label := "выключен"
	switch {
	case len(f) == 1 && f[0] == "off":
	case len(f) == 2 && (f[0] == "daily" || f[0] == "three"):
		clock = f[1]
		t, e := time.Parse("15:04", clock)
		if e != nil || t.Format("15:04") != clock {
			h.reply(ctx, chat, roastUsage)
			return errResponseSent
		}
		days = 84
		label = "вт, чт, сб в " + clock
		if f[0] == "daily" {
			days = 127
			label = "каждый день в " + clock
		}
	default:
		h.reply(ctx, chat, roastUsage)
		return errResponseSent
	}
	if err := h.Roasts.SetRoastSchedule(ctx, chat, days, clock, h.Now()); err != nil {
		return err
	}
	h.reply(ctx, chat, "🔥 Разнос киноклуба — "+label)
	return errResponseSent
}
