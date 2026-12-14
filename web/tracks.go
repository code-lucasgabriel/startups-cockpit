package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/practice"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// Evidence form limits.
const (
	maxMinutes = 600
	maxLinkLen = 2000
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

type itemOption struct {
	Track, ID, Title string
}

// evidenceForm is the evidence form's input, kept as typed so an error does
// not wipe it.
type evidenceForm struct {
	Track, Item, Minutes, SelfScore, Link, Note string
}

// logged describes the evidence just recorded, shown after the redirect.
type logged struct {
	TrackName  string
	ItemTitle  string
	Counted    bool
	Rule       string
	Spaced     bool
	NextReview time.Time
}

type tracksPage struct {
	base
	Tracks         []trackRow
	Session        tracks.Session
	Reviews        []reviewRow
	EnglishStreak  int
	PracticeStreak int
	StreakGoal     int
	Options        []itemOption
	Form           evidenceForm
	Errors         map[string]string
	Logged         *logged
	Accounts       []accountView
	CanSync        bool           // an account is connected and syncing is wired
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
	q := r.URL.Query()
	form := evidenceForm{Track: q.Get("track"), Item: q.Get("item")}
	s.renderTracks(w, r, http.StatusOK, form, nil)
}

func (s *server) renderTracks(w http.ResponseWriter, r *http.Request, status int, form evidenceForm, errs map[string]string) {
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
		Form:       form,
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
	}
	progress := tracks.AllProgress(s.d.Tracks, evidence, now)
	if b, ok := practice.Breadth(accts); ok {
		live := &liveBreakdown{Coverage: progress[model.TrackLiveCoding], Breadth: b, Share: practice.BreadthShare}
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
			p.Options = append(p.Options, itemOption{Track: t.ID, ID: it.ID, Title: it.Title})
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
	if id, err := strconv.ParseInt(r.URL.Query().Get("logged"), 10, 64); err == nil && errs == nil {
		p.Logged = s.loggedInfo(id, evidence)
	}
	s.render(w, status, "tracks", p)
}

// loggedInfo tells whether the evidence with the given id counted and when
// its item is due for review.
func (s *server) loggedInfo(id int64, evidence []model.Evidence) *logged {
	i := slices.IndexFunc(evidence, func(e model.Evidence) bool { return e.ID == id })
	if i < 0 {
		return nil
	}
	e := evidence[i]
	t, ok := s.d.Tracks[e.TrackID]
	if !ok {
		return nil
	}
	it, ok := t.Item(e.ItemID)
	if !ok {
		return nil
	}
	l := &logged{TrackName: t.Name, ItemTitle: it.Title, Counted: tracks.Counts(t, it, e), Rule: t.Evidence, Spaced: t.Spaced}
	if l.Counted && t.Spaced {
		l.NextReview = tracks.NextReview(counting(t, evidence)[it.ID])
	}
	return l
}

// handleEvidence records a practice result. The redirect lands on /tracks
// with the new id, which shows whether it counted and the next review.
func (s *server) handleEvidence(w http.ResponseWriter, r *http.Request) {
	pf := r.PostForm
	form := evidenceForm{
		Track:     strings.TrimSpace(pf.Get("track")),
		Item:      strings.TrimSpace(pf.Get("item")),
		Minutes:   strings.TrimSpace(pf.Get("minutes")),
		SelfScore: strings.TrimSpace(pf.Get("self_score")),
		Link:      strings.TrimSpace(pf.Get("link")),
		Note:      strings.TrimSpace(pf.Get("note")),
	}
	e, errs := s.validateEvidence(form)
	if len(errs) > 0 {
		s.renderTracks(w, r, http.StatusUnprocessableEntity, form, errs)
		return
	}
	t := s.d.Tracks[e.TrackID]
	it, _ := t.Item(e.ItemID)
	if t.Spaced && tracks.Counts(t, it, e) {
		evidence, err := s.d.Store.ListEvidence(t.ID)
		if err != nil {
			s.serverError(w, err)
			return
		}
		e.NextReview = tracks.NextReview(append(counting(t, evidence)[it.ID], e))
	}
	id, err := s.d.Store.AddEvidence(e)
	if err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/tracks?logged=%d#registrar", id))
}

func (s *server) validateEvidence(f evidenceForm) (model.Evidence, map[string]string) {
	errs := map[string]string{}
	e := model.Evidence{TrackID: f.Track, ItemID: f.Item, At: s.now(), Link: f.Link, Note: f.Note}
	t, ok := s.d.Tracks[f.Track]
	switch {
	case f.Track == "":
		errs["track"] = "Escolha a trilha."
	case !ok:
		errs["track"] = "Trilha desconhecida."
	case f.Item == "":
		errs["item"] = "Informe o item."
	default:
		if _, ok := t.Item(f.Item); !ok {
			errs["item"] = fmt.Sprintf("O item %q não existe na trilha %s.", f.Item, t.Name)
		}
	}
	if f.Minutes != "" {
		n, err := strconv.Atoi(f.Minutes)
		if err != nil || n < 0 || n > maxMinutes {
			errs["minutes"] = fmt.Sprintf("Minutos deve ser um número de 0 a %d.", maxMinutes)
		}
		e.Minutes = n
	}
	if f.SelfScore != "" {
		n, err := strconv.Atoi(f.SelfScore)
		if err != nil || n < 1 || n > 5 {
			errs["self_score"] = "A autoavaliação vai de 1 a 5."
		}
		e.SelfScore = n
	}
	if f.Link != "" {
		u, err := url.Parse(f.Link)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(f.Link) > maxLinkLen {
			errs["link"] = "O link deve ser uma URL http(s) completa."
		}
	}
	if len(f.Note) > maxNotesLen {
		errs["note"] = fmt.Sprintf("A nota deve ter no máximo %d caracteres.", maxNotesLen)
	}
	if len(errs) > 0 {
		return e, errs
	}
	return e, nil
}
