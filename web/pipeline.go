package web

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// gapStates are the applications whose required skills feed the gaps
// ("lacunas"): jobs you saved or are still in process with.
var gapStates = []string{model.StateSaved, model.StateApplied, model.StateScreening, model.StateInterviewing, model.StateOffer}

// maxGaps is how many skills the gaps table lists.
const maxGaps = 12

type card struct {
	Job     model.Job
	App     model.Application
	Fit     int
	HasFit  bool
	Changed time.Time
}

type column struct {
	State string
	Title string
	Cards []card
}

type followRow struct {
	pipeline.FollowUp
	Job model.Job
}

type gapRow struct {
	Skill string
	Count int
	Share float64
	Level int
	Gap   bool // level below 2: weak or missing
}

type pipelinePage struct {
	base
	Columns     []column
	Dismissed   int
	FollowUps   []followRow
	Funnel      pipeline.Funnel
	MedianApply time.Duration
	HasMedian   bool
	Gaps        []gapRow
	GapJobs     int
}

func (s *server) handlePipeline(w http.ResponseWriter, r *http.Request) {
	apps, err := s.d.Store.ListApplications()
	if err != nil {
		s.serverError(w, err)
		return
	}
	jobs := map[string]model.Job{}
	firstSeen := map[string]time.Time{}
	for _, a := range apps {
		j, err := s.d.Store.GetJob(a.JobID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		jobs[a.JobID] = j
		firstSeen[a.JobID] = j.FirstSeen
	}

	p := pipelinePage{base: s.base("Pipeline", "pipeline")}
	cols := []column{
		{State: model.StateNew, Title: "Novas"},
		{State: model.StateSaved, Title: "Salvas"},
		{State: model.StateApplied, Title: "Aplicadas"},
		{State: model.StateScreening, Title: "Triagem"},
		{State: model.StateInterviewing, Title: "Entrevistas"},
		{State: model.StateOffer, Title: "Oferta"},
		{State: "final", Title: "Encerradas"},
	}
	index := map[string]int{}
	for i, c := range cols {
		index[c.State] = i
	}
	for _, a := range apps {
		j, ok := jobs[a.JobID]
		if !ok {
			continue
		}
		if a.State == model.StateDismissed {
			p.Dismissed++
			continue
		}
		c := card{Job: j, App: a, Changed: a.UpdatedAt}
		if n := len(a.History); n > 0 {
			c.Changed = a.History[n-1].At
		}
		if sc, _, err := s.d.Store.GetScore(j.ID); err == nil {
			c.Fit, c.HasFit = sc.Fit, true
		}
		i, ok := index[a.State]
		if !ok {
			i = index["final"]
		}
		cols[i].Cards = append(cols[i].Cards, c)
	}
	// "Novas" only shows when something is there (notes on a job create an
	// application in new).
	if len(cols[0].Cards) == 0 {
		cols = cols[1:]
	}
	p.Columns = cols

	for _, f := range pipeline.FollowUps(apps, s.now(), 0) {
		if j, ok := jobs[f.JobID]; ok {
			p.FollowUps = append(p.FollowUps, followRow{FollowUp: f, Job: j})
		}
	}
	p.Funnel = pipeline.ComputeFunnel(apps)
	p.MedianApply = pipeline.MedianTimeToApply(apps, firstSeen)
	p.HasMedian = p.Funnel.Applied > 0
	p.Gaps, p.GapJobs = s.gaps(apps, jobs)
	s.render(w, http.StatusOK, "pipeline", p)
}

// gaps computes, over the jobs saved or in process, the share that requires
// each skill and the user's level in it. Skills the user is weak in come
// first among equal shares.
func (s *server) gaps(apps []model.Application, jobs map[string]model.Job) ([]gapRow, int) {
	counts := map[string]int{}
	n := 0
	for _, a := range apps {
		j, ok := jobs[a.JobID]
		if !ok || !slices.Contains(gapStates, a.State) {
			continue
		}
		n++
		seen := map[string]bool{}
		for _, sk := range j.SkillsRequired {
			if !seen[sk] {
				seen[sk] = true
				counts[sk]++
			}
		}
	}
	if n == 0 {
		return nil, 0
	}
	out := make([]gapRow, 0, len(counts))
	for sk, c := range counts {
		lvl := s.profile().SkillLevel(sk)
		out = append(out, gapRow{Skill: sk, Count: c, Share: float64(c) / float64(n), Level: lvl, Gap: lvl < 2})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.Level != b.Level {
			return a.Level < b.Level
		}
		return a.Skill < b.Skill
	})
	if len(out) > maxGaps {
		out = out[:maxGaps]
	}
	return out, n
}
