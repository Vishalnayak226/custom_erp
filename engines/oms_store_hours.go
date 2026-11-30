package engines

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 332.15 Store opening hours (plan D7, ask 355).
//
// Store hours is set in the same form as Cut-off hours (148.27): HO=10-21,
// BLR=9:30-20:30, and *=10-21 for every store not named. The acceptance timer
// (332.6) counts a store's open minutes only - inside its hours, on days that
// are not Closed days - so a task sent at closing time is not rejected
// overnight. A store with no hours keeps the wall clock, as before, so an empty
// setting changes nothing.

const SettingStoreHours = "orders.store_hours"

func init() {
	RegisterSetting(SettingDefinition{Key: SettingStoreHours, Module: "Orders", Label: "Store hours", Type: SettingTypeString,
		Default: "", Description: "Open hours per store, 24-hour clock, for example: HO=10-21, BLR=9:30-20:30, *=10-21 for the rest. The pick-task timer counts open minutes only, and skips Closed days. Empty: always open."})
	settingChangeHooks[SettingStoreHours] = func(_, _, to, _ string) error {
		if _, bad := parseStoreHours(to); bad != "" {
			return &ValidationError{Code: "GLOBAL-0002", Message: fmt.Sprintf("Store hours: %q is not STORE=open-close, for example HO=10-21 or BLR=9:30-20:30, with close after open.", bad)}
		}
		return nil
	}
}

// storeHours is one store's open window, in minutes after midnight (open < close).
type storeHours struct{ open, close int }

// parseStoreHours reads the setting into lower-case store -> hours. bad is the
// first entry it cannot read ("" when all are good); the save refuses it, and
// a reader skips it.
func parseStoreHours(s string) (m map[string]storeHours, bad string) {
	m = map[string]storeHours{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		kv := strings.SplitN(p, "=", 2)
		var h storeHours
		ok := len(kv) == 2 && strings.TrimSpace(kv[0]) != ""
		if ok {
			span := strings.SplitN(strings.TrimSpace(kv[1]), "-", 2)
			ok = len(span) == 2
			if ok {
				var ok1, ok2 bool
				h.open, ok1 = parseClockMinutes(span[0])
				h.close, ok2 = parseClockMinutes(span[1])
				ok = ok1 && ok2 && h.close > h.open
			}
		}
		if !ok {
			if bad == "" {
				bad = p
			}
			continue
		}
		m[strings.ToLower(strings.TrimSpace(kv[0]))] = h
	}
	return m, bad
}

// parseClockMinutes reads "9", "09:30" or "24" as minutes after midnight.
func parseClockMinutes(s string) (int, bool) {
	s = strings.TrimSpace(s)
	hh, mm := s, "0"
	if i := strings.IndexByte(s, ':'); i >= 0 {
		hh, mm = s[:i], s[i+1:]
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(hh))
	m, err2 := strconv.Atoi(strings.TrimSpace(mm))
	if err1 != nil || err2 != nil || h < 0 || m < 0 || m > 59 || h*60+m > 24*60 {
		return 0, false
	}
	return h*60 + m, true
}

// hoursFor is the store's own hours, else the * entry; ok is false when the
// store keeps the wall clock.
func hoursFor(m map[string]storeHours, store string) (storeHours, bool) {
	if h, ok := m[strings.ToLower(strings.TrimSpace(store))]; ok {
		return h, true
	}
	h, ok := m["*"]
	return h, ok
}

// storeHoursDayCap bounds the days openMinutesReach walks (about eleven years).
const storeHoursDayCap = 4000

// openMinutesReach reports whether the store was open for at least need
// minutes between from and to: inside its hours, on days that are not closed.
// Both times are read in to's location (the business time zone).
func openMinutesReach(from, to time.Time, h storeHours, closed closedDays, need int) bool {
	if need <= 0 {
		return true
	}
	loc := to.Location()
	from = from.In(loc)
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	total := time.Duration(0)
	for i := 0; i < storeHoursDayCap && day.Before(to); i++ {
		if !closed.closed(day) {
			start := time.Date(day.Year(), day.Month(), day.Day(), 0, h.open, 0, 0, loc)
			end := time.Date(day.Year(), day.Month(), day.Day(), 0, h.close, 0, 0, loc)
			if start.Before(from) {
				start = from
			}
			if end.After(to) {
				end = to
			}
			if end.After(start) {
				total += end.Sub(start)
				if total >= time.Duration(need)*time.Minute {
					return true
				}
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	// Walked past the cap with time still left: a task that old has waited enough.
	return day.Before(to)
}
