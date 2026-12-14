package web

import (
	"net/http"
	"slices"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/practice"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

type itemRow struct {
	tracks.Item
	Status     string // done | overdue | todo
	NextReview time.Time
	Attempts   int    // pieces of evidence that counted
	Imported   string // platform label when a counting solve was imported
}

type trackRow struct {
	*tracks.Track
	Progress  float64
	Done      int
	Overdue   int
	IsEnglish bool
	Items     []itemRow
}

type reviewRow struct {
	tracks.Review
	DaysLate int
}

type tracksPage struct {
	base
	Tracks         []trackRow
	Session        tracks.Session
	Reviews        []reviewRow
	EnglishStreak  int
	PracticeStreak int
	StreakGoal     int
	Errors         map[string]string
	Accounts       []accountView
	CanSync        bool           // an account is connected and syncing is wired
	LastSync       time.Time      // most recent good sync of any account
	Live           *liveBreakdown // nil until a practice account synced
}

// trackOrder lists loop tracks first, in model.LoopTracks order, then the
// others sorted by id.
func (s *server) trackOrder() []string {
	var out []string
	for _, id := range model.LoopTracks {
		if _, ok := s.d.Tracks[id]; ok {
			out = append(out, id)
		}
	}
	for _, id := range tracks.IDs(s.d.Tracks) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// counting returns the evidence that counts for t, grouped by item id.
func counting(t *tracks.Track, evidence []model.Evidence) map[string][]model.Evidence {
	out := map[string][]model.Evidence{}
	for _, e := range evidence {
		if e.TrackID != t.ID {
			continue
		}
		if it, ok := t.Item(e.ItemID); ok && tracks.Counts(t, it, e) {
			out[e.ItemID] = append(out[e.ItemID], e)
		}
	}
	return out
}

func (s *server) handleTracks(w http.ResponseWriter, r *http.Request) {
	s.renderTracks(w, r, http.StatusOK, nil)
}

func (s *server) renderTracks(w http.ResponseWriter, r *http.Request, status int, errs map[string]string) {
	evidence, err := s.d.Store.ListEvidence("")
	if err != nil {
		s.serverError(w, err)
		return
	}
	now := s.now()
	p := tracksPage{
		base:       s.base("Trilhas de preparação", "tracks"),
		Session:    tracks.DailySession(s.d.Tracks, evidence, now),
		StreakGoal: tracks.StreakGoal,
		Errors:     errs,
	}
	accounts, accts, err := s.practiceAccounts()
	if err != nil {
		s.serverError(w, err)
		return
	}
	p.Accounts = accounts
	for _, a := range accounts {
		p.CanSync = p.CanSync || (a.Connected && s.d.SyncPractice != nil)
		if a.SyncedAt.After(p.LastSync) {
			p.LastSync = a.SyncedAt
		}
	}
	progress := tracks.AllProgress(s.d.Tracks, evidence, now)
	if b, ok := practice.Breadth(accts); ok {
		live := &liveBreakdown{Coverage: progress[model.TrackLiveCoding], Breadth: b,
			Share: practice.BreadthShare, CoverageShare: 1 - practice.BreadthShare,
			PointsTarget: practice.PointsTarget, RatingTarget: practice.RatingTarget, Accounts: accounts}
		for _, a := range accts {
			if !a.SyncedAt.IsZero() {
				live.Solved += a.Solved
				live.Rating = max(live.Rating, a.Rating)
			}
		}
		p.Live = live
	}
	practice.Apply(progress, accts)
	var allCounting []model.Evidence
	for _, id := range s.trackOrder() {
		t := s.d.Tracks[id]
		byItem := counting(t, evidence)
		row := trackRow{Track: t, Progress: progress[id], IsEnglish: id == model.TrackEnglish}
		for _, it := range t.Items {
			h := byItem[it.ID]
			allCounting = append(allCounting, h...)
			ir := itemRow{Item: it, Status: "todo", Attempts: len(h)}
			for _, e := range h {
				if e.Source != "" {
					ir.Imported = practice.Label(e.Source)
				}
			}
			if len(h) > 0 {
				ir.Status = "done"
				row.Done++
				if t.Spaced {
					ir.NextReview = tracks.NextReview(h)
					if now.After(ir.NextReview) {
						ir.Status = "overdue"
						row.Overdue++
					}
				}
			}
			row.Items = append(row.Items, ir)
		}
		if row.IsEnglish {
			var en []model.Evidence
			for _, h := range byItem {
				en = append(en, h...)
			}
			p.EnglishStreak = tracks.Streak(en, now, now.Location())
		}
		p.Tracks = append(p.Tracks, row)
	}
	p.PracticeStreak = tracks.Streak(allCounting, now, now.Location())
	for _, rv := range p.Session.Reviews {
		p.Reviews = append(p.Reviews, reviewRow{Review: rv, DaysLate: s.daysSince(rv.Due)})
	}
	s.render(w, status, "tracks", p)
}
