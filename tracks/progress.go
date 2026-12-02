package tracks

import (
	"sort"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// ReviewIntervals are the fixed spaced-repetition intervals, in days.
var ReviewIntervals = []int{1, 3, 7, 14, 30}

// StreakGoal is the streak length (days) that fills the English track.
const StreakGoal = 30

// OverdueWeight is how much a done item counts while its review is late.
const OverdueWeight = 0.5

// NextReview returns when an item should be reviewed next, given the
// evidence that counted for it. The order of history does not matter.
//
// The first success schedules a review 1 day later. Each later success at
// or after the scheduled review (on time or late) advances one step and
// schedules the next interval from the moment of that success: 3, 7, 14,
// then 30 days, repeating every 30 days after that. Successes before the
// scheduled review (early practice) do not move the schedule.
//
// It returns the zero time when history is empty.
func NextReview(history []model.Evidence) time.Time {
	if len(history) == 0 {
		return time.Time{}
	}
	h := sortedByTime(history)
	step := 0
	next := addDays(h[0].At, ReviewIntervals[step])
	for _, e := range h[1:] {
		if e.At.Before(next) {
			continue
		}
		if step < len(ReviewIntervals)-1 {
			step++
		}
		next = addDays(e.At, ReviewIntervals[step])
	}
	return next
}

// Progress returns the share (0-1) of items in t with counting evidence.
// On spaced tracks an item whose review is overdue (now after its next
// review) counts OverdueWeight until reviewed again.
//
// The English track is streak based: min(1, streak / StreakGoal), with the
// streak counted in now's location.
func Progress(t *Track, evidence []model.Evidence, now time.Time) float64 {
	if t == nil || len(t.Items) == 0 {
		return 0
	}
	byItem := countingByItem(t, evidence)
	if t.ID == model.TrackEnglish {
		var all []model.Evidence
		for _, h := range byItem {
			all = append(all, h...)
		}
		return min(1, float64(Streak(all, now, now.Location()))/StreakGoal)
	}
	var done float64
	for _, it := range t.Items {
		h := byItem[it.ID]
		if len(h) == 0 {
			continue
		}
		if t.Spaced && now.After(NextReview(h)) {
			done += OverdueWeight
		} else {
			done++
		}
	}
	return done / float64(len(t.Items))
}

// AllProgress returns Progress for every track, keyed by track id. This is
// the input of the readiness score.
func AllProgress(tracks map[string]*Track, evidence []model.Evidence, now time.Time) map[string]float64 {
	out := make(map[string]float64, len(tracks))
	for id, t := range tracks {
		out[id] = Progress(t, evidence, now)
	}
	return out
}

// Streak returns the number of consecutive calendar days, in loc, with at
// least one piece of evidence, ending today or yesterday. A streak that
// ended yesterday is still alive because today's session may not be done
// yet. The caller passes evidence that already counts (see Counts).
// A nil loc means now's location.
func Streak(evidence []model.Evidence, now time.Time, loc *time.Location) int {
	if loc == nil {
		loc = now.Location()
	}
	days := make(map[time.Time]bool, len(evidence))
	for _, e := range evidence {
		days[dayOf(e.At, loc)] = true
	}
	day := dayOf(now, loc)
	if !days[day] {
		day = prevDay(day)
		if !days[day] {
			return 0
		}
	}
	n := 0
	for days[day] {
		n++
		day = prevDay(day)
	}
	return n
}

// Review is an item due for spaced review.
type Review struct {
	TrackID string
	Item    Item
	Due     time.Time
}

// DueReviews returns the items of t whose review is overdue at now, most
// overdue first. Ties keep the track's item order. Tracks without spaced
// repetition have no reviews.
func DueReviews(t *Track, evidence []model.Evidence, now time.Time) []Item {
	rs := dueReviews(t, evidence, now)
	if len(rs) == 0 {
		return nil
	}
	items := make([]Item, len(rs))
	for i, r := range rs {
		items[i] = r.Item
	}
	return items
}

func dueReviews(t *Track, evidence []model.Evidence, now time.Time) []Review {
	if t == nil || !t.Spaced {
		return nil
	}
	byItem := countingByItem(t, evidence)
	var out []Review
	for _, it := range t.Items {
		h := byItem[it.ID]
		if len(h) == 0 {
			continue
		}
		if due := NextReview(h); now.After(due) {
			out = append(out, Review{TrackID: t.ID, Item: it, Due: due})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Due.Before(out[j].Due) })
	return out
}

// Session is the suggested practice for one day.
type Session struct {
	// NewProblem is the first live coding item, in list order, without
	// counting evidence. Nil when every problem is solved.
	NewProblem *Item
	// Reviews are the overdue items of every spaced track, most overdue
	// first; ties are ordered by track id, then item order.
	Reviews []Review
	// English is the daily English item; nil when the track is missing.
	English        *Item
	EnglishMinutes int
}

// DailySession suggests today's practice: one new problem, the due reviews
// and the 15-minute English session. The result depends only on its inputs.
func DailySession(tracks map[string]*Track, evidence []model.Evidence, now time.Time) Session {
	var s Session
	if lc := tracks[model.TrackLiveCoding]; lc != nil {
		byItem := countingByItem(lc, evidence)
		for i := range lc.Items {
			if len(byItem[lc.Items[i].ID]) == 0 {
				it := lc.Items[i]
				s.NewProblem = &it
				break
			}
		}
	}
	for _, id := range IDs(tracks) {
		s.Reviews = append(s.Reviews, dueReviews(tracks[id], evidence, now)...)
	}
	sort.SliceStable(s.Reviews, func(i, j int) bool { return s.Reviews[i].Due.Before(s.Reviews[j].Due) })
	if en := tracks[model.TrackEnglish]; en != nil && len(en.Items) > 0 {
		it := en.Items[0]
		s.English = &it
		s.EnglishMinutes = EnglishMinMinutes
	}
	return s
}

// countingByItem groups the evidence that counts for t by item id.
func countingByItem(t *Track, evidence []model.Evidence) map[string][]model.Evidence {
	items := make(map[string]Item, len(t.Items))
	for _, it := range t.Items {
		items[it.ID] = it
	}
	out := make(map[string][]model.Evidence)
	for _, e := range evidence {
		it, ok := items[e.ItemID]
		if ok && Counts(t, it, e) {
			out[e.ItemID] = append(out[e.ItemID], e)
		}
	}
	return out
}

func sortedByTime(es []model.Evidence) []model.Evidence {
	out := make([]model.Evidence, len(es))
	copy(out, es)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

func addDays(t time.Time, n int) time.Time { return t.AddDate(0, 0, n) }

// dayOf returns midnight of t's calendar day in loc, in UTC, so it can be
// used as a map key.
func dayOf(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func prevDay(d time.Time) time.Time { return d.AddDate(0, 0, -1) }
