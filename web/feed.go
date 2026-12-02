package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// feedLimit caps the feed so a large database still renders quickly.
const feedLimit = 500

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
	Filters  feedFilters
	Families []string
	Errors   []string
	Rows     []feedRow
	Back     string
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
			Job:        it.Job,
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
	s.render(w, status, "feed", feedPage{
		base:     s.base("Novas vagas elegíveis", "feed"),
		Filters:  ff,
		Families: families,
		Errors:   errs,
		Rows:     rows,
		Back:     r.URL.RequestURI(),
	})
}
