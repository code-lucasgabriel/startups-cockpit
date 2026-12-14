package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// feedLimit caps the feed so a large database still renders quickly.
const feedLimit = 500

// withFamily fills a job's family with the current title rules when it was
// stored without one, as the scorer does.
func withFamily(j model.Job) model.Job {
	if j.Family == "" {
		j.Family = normalize.Family(j.Title)
	}
	return j
}

// families are offered in the feed's family filter.
var families = []string{
	model.FamilyPlatform, model.FamilyInfra, model.FamilyDevtools, model.FamilyBackend,
	model.FamilyData, model.FamilyFrontend, model.FamilyWeb3, model.FamilyMobile,
}

type feedFilters struct {
	MinFit    string
	Family    string
	Filtered  bool
	Dismissed bool
	Days      string
}

type feedRow struct {
	Job        model.Job
	Fit        int
	Readiness  int
	Gap        string
	Decision   string
	State      string
	Fails      []string
	CanSave    bool
	CanDismiss bool
}

type feedPage struct {
	base
	Cluster  cluster
	Filters  feedFilters
	Families []string
	Errors   []string
	Rows     []feedRow
	Back     string
	Prompt   string // message for Claude Code to find more companies; empty when not wired
}

// parseFeedFilters reads the query string. Invalid numbers are reported and
// ignored, so a typo never empties the feed silently.
func (s *server) parseFeedFilters(r *http.Request) (store.FeedFilter, feedFilters, []string) {
	q := r.URL.Query()
	ff := feedFilters{
		MinFit:    strings.TrimSpace(q.Get("min_fit")),
		Family:    strings.TrimSpace(q.Get("family")),
		Filtered:  q.Get("filtered") != "",
		Dismissed: q.Get("dismissed") != "",
		Days:      strings.TrimSpace(q.Get("days")),
	}
	f := store.FeedFilter{IncludeFiltered: ff.Filtered, IncludeDismissed: ff.Dismissed, Family: ff.Family, Limit: feedLimit}
	var errs []string
	if ff.MinFit != "" {
		n, err := strconv.Atoi(ff.MinFit)
		if err != nil || n < 0 || n > 100 {
			errs = append(errs, "Fit mínimo deve ser um número de 0 a 100.")
		} else {
			f.MinFit = n
		}
	}
	if ff.Days != "" {
		n, err := strconv.Atoi(ff.Days)
		if err != nil || n < 1 || n > 3650 {
			errs = append(errs, "\"Novas desde\" deve ser um número de dias de 1 a 3650.")
		} else {
			f.NewSince = s.now().AddDate(0, 0, -n)
		}
	}
	return f, ff, errs
}

func (s *server) handleFeed(w http.ResponseWriter, r *http.Request) {
	if s.needsSetup() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	f, ff, errs := s.parseFeedFilters(r)
	items, err := s.d.Store.Feed(f)
	if err != nil {
		s.serverError(w, err)
		return
	}
	lv, err := s.loadLive()
	if err != nil {
		s.serverError(w, err)
		return
	}
	rows := make([]feedRow, 0, len(items))
	for _, it := range items {
		rd, gap, dec := lv.readiness(it.Job, it.Score)
		state := it.State
		if state == "" {
			state = model.StateNew
		}
		rows = append(rows, feedRow{
			Job:        withFamily(it.Job),
			Fit:        it.Score.Fit,
			Readiness:  rd,
			Gap:        gap,
			Decision:   dec,
			State:      it.State,
			Fails:      it.Score.HardFilterFails,
			CanSave:    pipeline.CanTransition(state, model.StateSaved),
			CanDismiss: pipeline.CanTransition(state, model.StateDismissed),
		})
	}
	status := http.StatusOK
	if len(errs) > 0 {
		status = http.StatusUnprocessableEntity
	}
	b := s.base("Novas vagas elegíveis", "feed")
	b.Flash = flashes[r.URL.Query().Get("ok")]
	var prompt string
	if s.d.SearchPrompt != nil {
		prompt = s.d.SearchPrompt()
	}
	s.render(w, status, "feed", feedPage{
		Prompt:   prompt,
		base:     b,
		Cluster:  s.cluster(rows),
		Filters:  ff,
		Families: families,
		Errors:   errs,
		Rows:     rows,
		Back:     r.URL.RequestURI(),
	})
}

// cluster is the feed's instrument cluster: dials and readouts that sum up
// the rows on screen.
type cluster struct {
	Count     int // rows shown
	BestFit   int
	TopFit    int // average fit of the 10 best
	Readiness int // average readiness of the 10 best by fit
	ApplyNow  int // rows whose decision is "apply now"
	Verify    int // rows with unknown eligibility
	VerifyPct int
	New24h    int // rows first seen in the last 24 hours
}

// cluster sums up rows, which arrive ordered by fit.
func (s *server) cluster(rows []feedRow) cluster {
	c := cluster{Count: len(rows)}
	if len(rows) == 0 {
		return c
	}
	top := rows[:min(10, len(rows))]
	var fit, ready int
	for _, r := range top {
		fit += r.Fit
		ready += r.Readiness
	}
	c.TopFit = (fit + len(top)/2) / len(top)
	c.Readiness = (ready + len(top)/2) / len(top)
	since := s.now().Add(-24 * time.Hour)
	for _, r := range rows {
		c.BestFit = max(c.BestFit, r.Fit)
		if r.Decision == score.DecisionApplyNow {
			c.ApplyNow++
		}
		if r.Job.BrazilEligible == model.EligibleUnknown || r.Job.BrazilEligible == "" {
			c.Verify++
		}
		if r.Job.FirstSeen.After(since) {
			c.New24h++
		}
	}
	c.VerifyPct = (100*c.Verify + len(rows)/2) / len(rows)
	return c
}
