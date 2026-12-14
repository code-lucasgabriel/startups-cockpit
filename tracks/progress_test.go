package tracks

import (
	"math"
	"reflect"
	"testing"
	"time"
	_ "time/tzdata" // America/Sao_Paulo even where the OS has no zoneinfo

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func saoPaulo(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	return loc
}

var t0 = time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)

func days(n float64) time.Duration { return time.Duration(n * 24 * float64(time.Hour)) }

func ev(track, item string, at time.Time) model.Evidence {
	return model.Evidence{TrackID: track, ItemID: item, At: at}
}

func lcTrack() *Track {
	return &Track{ID: model.TrackLiveCoding, Spaced: true, Items: []Item{
		{ID: "a", Title: "A", Difficulty: DifficultyEasy},
		{ID: "b", Title: "B", Difficulty: DifficultyMedium},
		{ID: "c", Title: "C", Difficulty: DifficultyHard},
	}}
}

// solved returns live coding evidence that counts for item (easy box).
func solved(item string, at time.Time) model.Evidence {
	e := ev(model.TrackLiveCoding, item, at)
	e.Minutes = 10
	return e
}

func TestCounts(t *testing.T) {
	easy := Item{ID: "x", Difficulty: DifficultyEasy}
	medium := Item{ID: "x", Difficulty: DifficultyMedium}
	hard := Item{ID: "x", Difficulty: DifficultyHard}
	plain := Item{ID: "x"}
	tests := []struct {
		name  string
		track string
		item  Item
		e     model.Evidence
		want  bool
	}{
		{"lc easy in time", model.TrackLiveCoding, easy, model.Evidence{Minutes: 15}, true},
		{"lc easy too slow", model.TrackLiveCoding, easy, model.Evidence{Minutes: 16}, false},
		{"lc medium in time", model.TrackLiveCoding, medium, model.Evidence{Minutes: 30}, true},
		{"lc medium too slow", model.TrackLiveCoding, medium, model.Evidence{Minutes: 31}, false},
		{"lc hard in time", model.TrackLiveCoding, hard, model.Evidence{Minutes: 45}, true},
		{"lc hard too slow", model.TrackLiveCoding, hard, model.Evidence{Minutes: 46}, false},
		{"lc no minutes", model.TrackLiveCoding, easy, model.Evidence{}, false},
		{"lc negative minutes", model.TrackLiveCoding, easy, model.Evidence{Minutes: -1}, false},
		{"lc unknown difficulty uses medium", model.TrackLiveCoding, plain, model.Evidence{Minutes: 30}, true},

		{"sd score 3 timed", model.TrackSystemDesign, plain, model.Evidence{SelfScore: 3, Minutes: 45}, true},
		{"sd score 5 untimed", model.TrackSystemDesign, plain, model.Evidence{SelfScore: 5}, true},
		{"sd score 2", model.TrackSystemDesign, plain, model.Evidence{SelfScore: 2, Minutes: 40}, false},
		{"sd over time", model.TrackSystemDesign, plain, model.Evidence{SelfScore: 4, Minutes: 46}, false},
		{"sd score out of range", model.TrackSystemDesign, plain, model.Evidence{SelfScore: 6, Minutes: 30}, false},
		{"sd negative minutes", model.TrackSystemDesign, plain, model.Evidence{SelfScore: 4, Minutes: -5}, false},

		{"star link score 3", model.TrackSTAR, plain, model.Evidence{Link: "rec", SelfScore: 3}, true},
		{"star no link", model.TrackSTAR, plain, model.Evidence{SelfScore: 5}, false},
		{"star low score", model.TrackSTAR, plain, model.Evidence{Link: "rec", SelfScore: 2}, false},
		{"screening link score 4", model.TrackScreenings, plain, model.Evidence{Link: "rec", SelfScore: 4}, true},
		{"screening no score", model.TrackScreenings, plain, model.Evidence{Link: "rec"}, false},

		{"positioning link", model.TrackPositioning, plain, model.Evidence{Link: "cv.pdf"}, true},
		{"positioning note only", model.TrackPositioning, plain, model.Evidence{Note: "done"}, false},
		{"negotiation link", model.TrackNegotiation, plain, model.Evidence{Link: "script"}, true},
		{"negotiation nothing", model.TrackNegotiation, plain, model.Evidence{Minutes: 60}, false},

		{"code review note", model.TrackCodeReview, plain, model.Evidence{Note: "comments"}, true},
		{"code review link", model.TrackCodeReview, plain, model.Evidence{Link: "gist"}, true},
		{"code review nothing", model.TrackCodeReview, plain, model.Evidence{Minutes: 30}, false},

		{"english 15 min score 1", model.TrackEnglish, plain, model.Evidence{Minutes: 15, SelfScore: 1}, true},
		{"english link score 5", model.TrackEnglish, plain, model.Evidence{Link: "rec", SelfScore: 5}, true},
		{"english 14 min", model.TrackEnglish, plain, model.Evidence{Minutes: 14, SelfScore: 3}, false},
		{"english no score", model.TrackEnglish, plain, model.Evidence{Minutes: 20}, false},
		{"english score 0", model.TrackEnglish, plain, model.Evidence{Minutes: 20, SelfScore: 0}, false},

		{"unknown track", "cooking", plain, model.Evidence{Link: "x", Note: "x", Minutes: 1, SelfScore: 5}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := &Track{ID: tc.track}
			e := tc.e
			e.TrackID, e.ItemID = tc.track, tc.item.ID
			if got := Counts(tr, tc.item, e); got != tc.want {
				t.Errorf("Counts = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCountsMismatch(t *testing.T) {
	tr := &Track{ID: model.TrackCodeReview}
	item := Item{ID: "x"}
	good := model.Evidence{TrackID: model.TrackCodeReview, ItemID: "x", Note: "n"}
	if !Counts(tr, item, good) {
		t.Fatal("baseline should count")
	}
	other := good
	other.ItemID = "y"
	if Counts(tr, item, other) {
		t.Error("evidence for another item counted")
	}
	other = good
	other.TrackID = model.TrackEnglish
	if Counts(tr, item, other) {
		t.Error("evidence for another track counted")
	}
	if Counts(nil, item, good) {
		t.Error("nil track counted")
	}
}

func TestNextReview(t *testing.T) {
	d := func(n float64) time.Time { return t0.Add(days(n)) }
	tests := []struct {
		name string
		at   []time.Time
		want time.Time
	}{
		{"empty", nil, time.Time{}},
		{"first success", []time.Time{d(0)}, d(1)},
		{"early practice ignored", []time.Time{d(0), d(0.5)}, d(1)},
		{"on time second", []time.Time{d(0), d(1)}, d(4)},
		{"exactly on due", []time.Time{d(0), d(1), d(4)}, d(11)},
		{"full ladder", []time.Time{d(0), d(1), d(4), d(11), d(25)}, d(55)},
		{"cap repeats 30", []time.Time{d(0), d(1), d(4), d(11), d(25), d(55)}, d(85)},
		{"cap keeps repeating", []time.Time{d(0), d(1), d(4), d(11), d(25), d(55), d(85)}, d(115)},
		{"late review counts from review", []time.Time{d(0), d(5)}, d(8)},
		{"very late review advances one step only", []time.Time{d(0), d(100)}, d(103)},
		{"early then on time", []time.Time{d(0), d(1), d(2), d(4)}, d(11)},
		{"unordered input", []time.Time{d(4), d(0), d(1)}, d(11)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var h []model.Evidence
			for _, at := range tc.at {
				h = append(h, solved("a", at))
			}
			if got := NextReview(h); !got.Equal(tc.want) {
				t.Errorf("NextReview = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNextReviewDoesNotMutate(t *testing.T) {
	h := []model.Evidence{solved("a", t0.Add(days(1))), solved("a", t0)}
	NextReview(h)
	if !h[0].At.Equal(t0.Add(days(1))) {
		t.Fatal("NextReview reordered its input")
	}
}

func TestProgressOverdue(t *testing.T) {
	tr := lcTrack()
	tests := []struct {
		name string
		ev   []model.Evidence
		now  time.Time
		want float64
	}{
		{"nothing", nil, t0, 0},
		{"one solved, not due", []model.Evidence{solved("a", t0)}, t0.Add(days(0.5)), 1.0 / 3},
		{"one solved, exactly due", []model.Evidence{solved("a", t0)}, t0.Add(days(1)), 1.0 / 3},
		{"one solved, overdue", []model.Evidence{solved("a", t0)}, t0.Add(days(2)), 0.5 / 3},
		{"overdue then reviewed", []model.Evidence{solved("a", t0), solved("a", t0.Add(days(1.5)))}, t0.Add(days(2)), 1.0 / 3},
		{"failed attempt does not count", []model.Evidence{{TrackID: model.TrackLiveCoding, ItemID: "c", At: t0, Minutes: 90}}, t0, 0},
		{"all solved, one overdue", []model.Evidence{solved("a", t0), solved("b", t0.Add(days(3))), solved("c", t0.Add(days(3)))}, t0.Add(days(3.5)), 2.5 / 3},
		{"other track ignored", []model.Evidence{{TrackID: model.TrackSTAR, ItemID: "a", At: t0, Link: "x", SelfScore: 5}}, t0, 0},
		{"unknown item ignored", []model.Evidence{solved("zzz", t0)}, t0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Progress(tr, tc.ev, tc.now); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("Progress = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestProgressNotSpacedNeverDecays(t *testing.T) {
	tr := &Track{ID: model.TrackPositioning, Items: []Item{{ID: "cv"}, {ID: "li"}}}
	e := model.Evidence{TrackID: model.TrackPositioning, ItemID: "cv", At: t0, Link: "cv.pdf"}
	if got := Progress(tr, []model.Evidence{e}, t0.Add(days(365))); got != 0.5 {
		t.Errorf("Progress = %v, want 0.5", got)
	}
}

func TestProgressEmpty(t *testing.T) {
	if Progress(nil, nil, t0) != 0 {
		t.Error("nil track")
	}
	if Progress(&Track{ID: model.TrackSTAR}, nil, t0) != 0 {
		t.Error("track without items")
	}
}

func englishEv(at time.Time) model.Evidence {
	return model.Evidence{TrackID: model.TrackEnglish, ItemID: "daily-session", At: at, Minutes: 15, SelfScore: 3}
}

func TestProgressEnglishStreak(t *testing.T) {
	loc := saoPaulo(t)
	tr := &Track{ID: model.TrackEnglish, Items: []Item{{ID: "daily-session"}}}
	now := time.Date(2026, 3, 10, 20, 0, 0, 0, loc)
	var ev []model.Evidence
	for i := range 6 {
		ev = append(ev, englishEv(now.AddDate(0, 0, -i)))
	}
	// A session that does not count (no self-score) must not extend it.
	bad := englishEv(now.AddDate(0, 0, -6))
	bad.SelfScore = 0
	ev = append(ev, bad)
	if got, want := Progress(tr, ev, now), 6.0/30; math.Abs(got-want) > 1e-9 {
		t.Errorf("Progress = %v, want %v", got, want)
	}
	var long []model.Evidence
	for i := range 45 {
		long = append(long, englishEv(now.AddDate(0, 0, -i)))
	}
	if got := Progress(tr, long, now); got != 1 {
		t.Errorf("Progress with 45-day streak = %v, want 1", got)
	}
}

func TestStreak(t *testing.T) {
	loc := saoPaulo(t)
	at := func(day, hour, minute int) model.Evidence {
		return englishEv(time.Date(2026, 1, day, hour, minute, 0, 0, loc))
	}
	// now is 01:00 on Jan 10 in São Paulo, 04:00 UTC.
	now := time.Date(2026, 1, 10, 1, 0, 0, 0, loc)
	tests := []struct {
		name string
		ev   []model.Evidence
		loc  *time.Location
		want int
	}{
		{"none", nil, loc, 0},
		{"today only", []model.Evidence{at(10, 0, 30)}, loc, 1},
		{"yesterday keeps streak alive", []model.Evidence{at(9, 10, 0), at(8, 10, 0)}, loc, 2},
		{"gap two days ago breaks", []model.Evidence{at(8, 10, 0), at(7, 10, 0)}, loc, 0},
		{"today and three days", []model.Evidence{at(10, 0, 5), at(9, 23, 59), at(8, 0, 0), at(7, 12, 0), at(5, 12, 0)}, loc, 4},
		{"two sessions same day count once", []model.Evidence{at(9, 8, 0), at(9, 20, 0)}, loc, 1},
		// 23:30 on Jan 9 in São Paulo is 02:30 on Jan 10 in UTC. Counted in
		// UTC it lands on the same day as the 00:30 session.
		{"local day boundary", []model.Evidence{at(9, 23, 30), at(10, 0, 30)}, loc, 2},
		{"same events in UTC", []model.Evidence{at(9, 23, 30), at(10, 0, 30)}, time.UTC, 1},
		{"nil loc uses now's location", []model.Evidence{at(9, 23, 30), at(10, 0, 30)}, nil, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Streak(tc.ev, now, tc.loc); got != tc.want {
				t.Errorf("Streak = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestDueReviews(t *testing.T) {
	tr := lcTrack()
	ev := []model.Evidence{
		solved("a", t0.Add(days(2))), // due d3
		solved("b", t0),              // due d1: most overdue
		solved("c", t0.Add(days(2))), // due d3, tie with a: list order
	}
	got := DueReviews(tr, ev, t0.Add(days(5)))
	var ids []string
	for _, it := range got {
		ids = append(ids, it.ID)
	}
	if want := []string{"b", "a", "c"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("order = %v, want %v", ids, want)
	}
	if got := DueReviews(tr, ev, t0.Add(days(2.5))); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("only b should be due, got %+v", got)
	}
	if got := DueReviews(tr, ev, t0); got != nil {
		t.Errorf("nothing due yet, got %+v", got)
	}
	notSpaced := &Track{ID: model.TrackCodeReview, Items: []Item{{ID: "a"}}}
	cr := []model.Evidence{{TrackID: model.TrackCodeReview, ItemID: "a", At: t0, Note: "n"}}
	if got := DueReviews(notSpaced, cr, t0.Add(days(90))); got != nil {
		t.Errorf("non-spaced track has reviews: %+v", got)
	}
}

func TestAllProgress(t *testing.T) {
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	ev := []model.Evidence{
		{TrackID: model.TrackPositioning, ItemID: "cv-international", At: t0, Link: "cv.pdf"},
		solved("two-sum", t0),
	}
	got := AllProgress(all, ev, t0)
	if len(got) != len(all) {
		t.Fatalf("got %d entries, want %d", len(got), len(all))
	}
	pos := all[model.TrackPositioning]
	if want := 1 / float64(len(pos.Items)); math.Abs(got[model.TrackPositioning]-want) > 1e-9 {
		t.Errorf("positioning = %v, want %v", got[model.TrackPositioning], want)
	}
	if want := 1 / float64(len(all[model.TrackLiveCoding].Items)); math.Abs(got[model.TrackLiveCoding]-want) > 1e-9 {
		t.Errorf("live coding = %v, want %v", got[model.TrackLiveCoding], want)
	}
	for id, p := range got {
		if p < 0 || p > 1 {
			t.Errorf("%s progress out of range: %v", id, p)
		}
	}
}

func TestDailySession(t *testing.T) {
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	lc := all[model.TrackLiveCoding]
	first, second := lc.Items[0], lc.Items[1]
	sdEv := model.Evidence{TrackID: model.TrackSystemDesign, ItemID: "rate-limiter", At: t0, SelfScore: 4, Minutes: 40}
	ev := []model.Evidence{
		solved(first.ID, t0.Add(days(1))), // due d2
		sdEv,                              // due d1: first in reviews
		{TrackID: model.TrackLiveCoding, ItemID: second.ID, At: t0, Minutes: 999}, // failed
	}
	now := t0.Add(days(4))

	s := DailySession(all, ev, now)
	if s.NewProblem == nil || s.NewProblem.ID != second.ID {
		t.Errorf("NewProblem = %+v, want %s (failed attempts stay unsolved)", s.NewProblem, second.ID)
	}
	if len(s.Reviews) != 2 {
		t.Fatalf("reviews = %+v, want 2", s.Reviews)
	}
	if s.Reviews[0].TrackID != model.TrackSystemDesign || s.Reviews[0].Item.ID != "rate-limiter" {
		t.Errorf("first review = %+v, want system design rate-limiter", s.Reviews[0])
	}
	if s.Reviews[1].Item.ID != first.ID || !s.Reviews[1].Due.Equal(t0.Add(days(2))) {
		t.Errorf("second review = %+v", s.Reviews[1])
	}
	if s.English == nil || s.English.ID != "daily-session" || s.EnglishMinutes != 15 {
		t.Errorf("english = %+v, %d min", s.English, s.EnglishMinutes)
	}

	for range 20 {
		if again := DailySession(all, ev, now); !reflect.DeepEqual(again, s) {
			t.Fatalf("not deterministic:\n%+v\n%+v", again, s)
		}
	}
}

func TestDailySessionTieOrderAndEdges(t *testing.T) {
	lc := &Track{ID: model.TrackLiveCoding, Spaced: true, Items: []Item{{ID: "x", Difficulty: DifficultyEasy}}}
	sd := &Track{ID: model.TrackSystemDesign, Spaced: true, Items: []Item{{ID: "y"}}}
	tracks := map[string]*Track{model.TrackLiveCoding: lc, model.TrackSystemDesign: sd}
	ev := []model.Evidence{
		solved("x", t0),
		{TrackID: model.TrackSystemDesign, ItemID: "y", At: t0, SelfScore: 3},
	}
	s := DailySession(tracks, ev, t0.Add(days(3)))
	if s.NewProblem != nil {
		t.Errorf("all solved, got NewProblem %+v", s.NewProblem)
	}
	if s.English != nil || s.EnglishMinutes != 0 {
		t.Errorf("no english track, got %+v", s.English)
	}
	if len(s.Reviews) != 2 || s.Reviews[0].TrackID != model.TrackLiveCoding || s.Reviews[1].TrackID != model.TrackSystemDesign {
		t.Errorf("ties must be ordered by track id: %+v", s.Reviews)
	}
	if empty := DailySession(nil, nil, t0); empty.NewProblem != nil || empty.Reviews != nil || empty.English != nil {
		t.Errorf("empty input: %+v", empty)
	}
}
