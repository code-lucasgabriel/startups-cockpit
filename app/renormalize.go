package app

import (
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// remoteOnlySources list only remote jobs, so their collectors always mark
// a job remote. The store does not keep that flag.
var remoteOnlySources = map[string]bool{"himalayas": true, "remoteok": true, "remotive": true, "wwr": true}

// Renormalize re-runs the current rules (eligibility, salary, family, level,
// contract, skills) on every stored job, open or gone, from the text the
// store keeps, and then rescores the open jobs. First and last seen, tags,
// applications, notes and history are left as they are. It returns how
// many jobs were updated and how many were rescored.
func (a *App) Renormalize() (updated, rescored int, err error) {
	if err := a.fixFX(); err != nil {
		return 0, 0, err
	}
	jobs, err := a.Store.ListJobs(store.JobFilter{IncludeGone: true})
	if err != nil {
		return 0, 0, err
	}
	n := normalize.New(a.Dicts, a.EffectiveConfig())
	fresh := make([]model.Job, len(jobs))
	for i, j := range jobs {
		fresh[i] = n.Renormalize(j, storedRemote(j))
	}
	updated, err = a.Store.UpdateNormalized(fresh)
	if err != nil {
		return 0, 0, err
	}
	rescored, err = a.Rescore()
	return updated, rescored, err
}

// storedRemote rebuilds the collector's remote flag: remote-only boards, or
// a location that says remote (what the ATS collectors check).
func storedRemote(j model.Job) bool {
	loc := strings.ToLower(j.Location)
	return remoteOnlySources[j.Source] || strings.Contains(loc, "remote") || strings.Contains(loc, "remoto")
}
