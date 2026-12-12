package app

import (
	"errors"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// Progress returns the progress (0-1) of every track at now, from the
// evidence in the store. Without a store every track is at 0.
func (a *App) Progress() (map[string]float64, error) {
	ev, err := a.evidence()
	if err != nil {
		return nil, err
	}
	progress := tracks.AllProgress(a.Tracks, ev, a.nowIn())
	if err := a.applyPractice(progress); err != nil {
		return nil, err
	}
	return progress, nil
}

func (a *App) evidence() ([]model.Evidence, error) {
	if a.Store == nil {
		return nil, nil
	}
	return a.Store.ListEvidence("")
}

// nowIn is now in the profile's timezone, so day-based rules (streak,
// English track) count days where the user lives.
func (a *App) nowIn() time.Time { return a.now().In(a.Location()) }

// CompanyWeights returns the interview loop weights learned per company from
// the interview logs of the applications.
func (a *App) CompanyWeights() (map[string]map[string]float64, error) {
	apps, err := a.Store.ListApplications()
	if err != nil {
		return nil, err
	}
	jobCompany := map[string]string{}
	for _, ap := range apps {
		if len(ap.InterviewLog) == 0 {
			continue
		}
		j, err := a.Store.GetJob(ap.JobID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		jobCompany[ap.JobID] = j.CompanyID
	}
	return pipeline.CompanyLoopWeights(apps, jobCompany), nil
}

// Evaluate scores one job with the current progress and company weights.
func (a *App) Evaluate(j model.Job) (model.Score, error) {
	progress, err := a.Progress()
	if err != nil {
		return model.Score{}, err
	}
	var company map[string]float64
	if a.Store != nil {
		cw, err := a.CompanyWeights()
		if err != nil {
			return model.Score{}, err
		}
		company = cw[j.CompanyID]
	}
	return score.Evaluate(j, a.Profile, a.EffectiveConfig(), progress, company), nil
}

// Decide returns the decision for a stored score with the configured
// thresholds. Callers that show a decision use it rather than the stored
// field, so a score saved under older rules or thresholds still shows the
// decision Evaluate would store today.
func (a *App) Decide(sc model.Score) string {
	return score.Decide(sc, a.Config.Decision)
}

// Rescore recomputes and saves the score of every open job: fit, readiness
// from the current track progress, the company's interview weights and the
// decision. It returns how many jobs were scored.
func (a *App) Rescore() (int, error) {
	jobs, err := a.Store.ListJobs(store.JobFilter{})
	if err != nil {
		return 0, err
	}
	progress, err := a.Progress()
	if err != nil {
		return 0, err
	}
	cw, err := a.CompanyWeights()
	if err != nil {
		return 0, err
	}
	cfg := a.EffectiveConfig()
	now := a.now()
	for i, j := range jobs {
		sc := score.Evaluate(j, a.Profile, cfg, progress, cw[j.CompanyID])
		if err := a.Store.SaveScore(sc, now); err != nil {
			return i, err
		}
	}
	return len(jobs), nil
}
