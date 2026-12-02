package clubprofile

import "time"

func WeekKey(slot time.Time, zone string) (string, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return "", err
	}
	local := slot.In(loc)
	return local.AddDate(0, 0, -(int(local.Weekday())+6)%7).Format(time.DateOnly), nil
}

// ResearchSlot respects frozen roles, including newly added ordinary slots in a frozen week.
func ResearchSlot(schedules []Schedule, sc Schedule, slot time.Time) bool {
	return SlotRole(schedules, sc, slot) == "research"
}
func SlotRole(schedules []Schedule, sc Schedule, slot time.Time) string {
	week, err := WeekKey(slot, sc.Zone)
	if err != nil || !sc.Enabled {
		return ""
	}
	for _, s := range schedules {
		if _, exists := s.WeekRoles[week]; exists {
			return sc.WeekRoles[week]
		}
	}
	return WeeklyRoles(schedules)[sc.ID]
}
