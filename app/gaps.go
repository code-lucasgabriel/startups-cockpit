package app

import (
	"errors"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// gapStates are the application states whose jobs feed the gaps report:
// what the user saved or is pursuing.
var gapStates = []string{model.StateSaved, model.StateApplied, model.StateScreening, model.StateInterviewing, model.StateOffer}

// SkillGap is how often a skill is required and the user's level in it.
type SkillGap struct {
	Skill string
	Jobs  int     // jobs requiring it
	Share float64 // Jobs / total jobs considered
	Level int     // the user's level, 0-3
}

// TrackGap aggregates a preparation track's gap across jobs.
type TrackGap struct {
	Track    string
	Name     string
	Progress float64 // current progress, 0-1
	Biggest  int     // jobs where it is the biggest gap
	// Weight is the mean loop weight of the track over the jobs: how much
	// of the interview it represents on average.
	Weight float64
	// Gap is the mean of weight × (1 − progress): the readiness points
	// (0-1) the track is costing on average.
	Gap float64
}

// GapsReport is the weekly view of plan section 3: the skills most required
// by the saved and applied jobs, and the tracks holding readiness back.
type GapsReport struct {
	// Basis is "pipeline" when the report uses saved/applied jobs, or
	// "feed" when there are none and it falls back to the open feed.
	Basis  string
	Jobs   int
	Skills []SkillGap // by share desc, then level asc, then name
	Tracks []TrackGap // by gap desc
}

// Gaps builds the gaps report.
func (a *App) Gaps() (GapsReport, error) {
	rep := GapsReport{Basis: "pipeline"}
	apps, err := a.Store.ListApplications(gapStates...)
	if err != nil {
		return rep, err
	}
	var jobs []model.Job
	for _, ap := range apps {
		j, err := a.Store.GetJob(ap.JobID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return rep, err
		}
		jobs = append(jobs, j)
	}
	if len(jobs) == 0 {
		rep.Basis = "feed"
		items, err := a.Store.Feed(store.FeedFilter{})
		if err != nil {
			return rep, err
		}
		for _, it := range items {
			jobs = append(jobs, it.Job)
		}
	}
	rep.Jobs = len(jobs)
	if len(jobs) == 0 {
		return rep, nil
	}

	counts := map[string]int{}
	for _, j := range jobs {
		seen := map[string]bool{}
		for _, s := range j.SkillsRequired {
			if !seen[s] {
				seen[s] = true
				counts[s]++
			}
		}
	}
	for s, n := range counts {
		rep.Skills = append(rep.Skills, SkillGap{
			Skill: s, Jobs: n, Share: float64(n) / float64(len(jobs)), Level: a.Profile.SkillLevel(s),
		})
	}
	slices.SortFunc(rep.Skills, func(x, y SkillGap) int {
		switch {
		case x.Jobs != y.Jobs:
			return y.Jobs - x.Jobs
		case x.Level != y.Level:
			return x.Level - y.Level
		}
		return strings.Compare(x.Skill, y.Skill)
	})

	progress, err := a.Progress()
	if err != nil {
		return rep, err
	}
	cw, err := a.CompanyWeights()
	if err != nil {
		return rep, err
	}
	byTrack := map[string]*TrackGap{}
	for _, id := range model.LoopTracks {
		byTrack[id] = &TrackGap{Track: id, Name: a.TrackName(id), Progress: clamp01(progress[id])}
	}
	for _, j := range jobs {
		w := score.LoopWeights(j, cw[j.CompanyID])
		for id, tg := range byTrack {
			tg.Weight += w[id]
			tg.Gap += w[id] * (1 - tg.Progress)
		}
		if _, gap := score.Readiness(j, progress, cw[j.CompanyID]); gap != "" {
			if tg, ok := byTrack[gap]; ok {
				tg.Biggest++
			}
		}
	}
	for _, id := range model.LoopTracks {
		tg := byTrack[id]
		tg.Weight /= float64(len(jobs))
		tg.Gap /= float64(len(jobs))
		rep.Tracks = append(rep.Tracks, *tg)
	}
	slices.SortStableFunc(rep.Tracks, func(x, y TrackGap) int {
		switch {
		case x.Gap > y.Gap:
			return -1
		case x.Gap < y.Gap:
			return 1
		}
		return 0
	})
	return rep, nil
}

func clamp01(v float64) float64 {
	return min(1, max(0, v))
}
