package app

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// ErrJobNotFound is returned for an unknown job id.
var ErrJobNotFound = errors.New("vaga não encontrada")

func (a *App) getJob(id string) (model.Job, error) {
	j, err := a.Store.GetJob(id)
	if errors.Is(err, store.ErrNotFound) {
		return j, fmt.Errorf("%w: %s", ErrJobNotFound, id)
	}
	return j, err
}

func (a *App) getOrNewApplication(jobID string) (model.Application, error) {
	ap, err := a.Store.GetApplication(jobID)
	if errors.Is(err, store.ErrNotFound) {
		return pipeline.NewApplication(jobID, a.now()), nil
	}
	return ap, err
}

// Transition moves a job's application to state to, following the pipeline
// diagram. A job with no application starts at new.
func (a *App) Transition(jobID, to, note string) (model.Application, error) {
	j, err := a.getJob(jobID)
	if err != nil {
		return model.Application{}, err
	}
	ap, err := a.getOrNewApplication(j.ID)
	if err != nil {
		return ap, err
	}
	if err := pipeline.Transition(&ap, to, a.now(), note); err != nil {
		if errors.Is(err, pipeline.ErrInvalidTransition) {
			return ap, fmt.Errorf("%w (de %s só pode ir para: %v)", err, ap.State, pipeline.NextStates(ap.State))
		}
		return ap, err
	}
	return ap, a.Store.SaveApplication(ap, a.now())
}

// RecordInterview appends what an interview round asked (track ids) to the
// job's application and rescores, since the company's loop weights change.
func (a *App) RecordInterview(jobID string, trackIDs ...string) (model.Application, error) {
	j, err := a.getJob(jobID)
	if err != nil {
		return model.Application{}, err
	}
	ap, err := a.getOrNewApplication(j.ID)
	if err != nil {
		return ap, err
	}
	if err := pipeline.RecordInterview(&ap, trackIDs...); err != nil {
		return ap, err
	}
	if err := a.Store.SaveApplication(ap, a.now()); err != nil {
		return ap, err
	}
	_, err = a.Rescore()
	return ap, err
}

// LogResult is the outcome of recording evidence.
type LogResult struct {
	Evidence   model.Evidence
	Track      *tracks.Track
	Item       tracks.Item
	Counts     bool
	NextReview time.Time // zero when the track is not spaced or it did not count
}

// LogEvidence records practice evidence for a track item, tells whether it
// counts under the track's rule and schedules the next review. Readiness
// depends on progress, so every job is rescored.
func (a *App) LogEvidence(e model.Evidence) (LogResult, error) {
	t, ok := a.Tracks[e.TrackID]
	if !ok {
		return LogResult{}, fmt.Errorf("trilha desconhecida %q (conhecidas: %v)", e.TrackID, tracks.IDs(a.Tracks))
	}
	item, ok := t.Item(e.ItemID)
	if !ok {
		return LogResult{}, fmt.Errorf("item %q não existe na trilha %s", e.ItemID, t.ID)
	}
	if e.At.IsZero() {
		e.At = a.now()
	}
	res := LogResult{Track: t, Item: item, Counts: tracks.Counts(t, item, e)}
	if res.Counts && t.Spaced {
		prev, err := a.Store.ListEvidence(t.ID)
		if err != nil {
			return res, err
		}
		var hist []model.Evidence
		for _, p := range prev {
			if p.ItemID == item.ID && tracks.Counts(t, item, p) {
				hist = append(hist, p)
			}
		}
		res.NextReview = tracks.NextReview(append(hist, e))
		e.NextReview = res.NextReview
	}
	id, err := a.Store.AddEvidence(e)
	if err != nil {
		return res, err
	}
	e.ID = id
	res.Evidence = e
	_, err = a.Rescore()
	return res, err
}

// TrackStatus is one track's progress for display.
type TrackStatus struct {
	Track    *tracks.Track
	Progress float64
	Done     int // items with counting evidence
	Due      []tracks.Item
}

// TrackStatuses returns every track's progress and due reviews, in id
// order.
func (a *App) TrackStatuses() ([]TrackStatus, error) {
	ev, err := a.evidence()
	if err != nil {
		return nil, err
	}
	now := a.nowIn()
	counting := a.CountingEvidence(ev)
	var out []TrackStatus
	for _, id := range tracks.IDs(a.Tracks) {
		t := a.Tracks[id]
		var own []model.Evidence
		done := map[string]bool{}
		for _, e := range ev {
			if e.TrackID == id {
				own = append(own, e)
			}
		}
		for _, e := range counting {
			if e.TrackID == id {
				done[e.ItemID] = true
			}
		}
		out = append(out, TrackStatus{
			Track:    t,
			Progress: tracks.Progress(t, own, now),
			Done:     len(done),
			Due:      tracks.DueReviews(t, own, now),
		})
	}
	return out, nil
}

// Today returns the suggested practice session for today.
func (a *App) Today() (tracks.Session, error) {
	ev, err := a.evidence()
	if err != nil {
		return tracks.Session{}, err
	}
	return tracks.DailySession(a.Tracks, ev, a.nowIn()), nil
}

// TrackReadiness is one loop track's share in a job's readiness.
type TrackReadiness struct {
	Track    string
	Name     string
	Weight   float64
	Progress float64
}

// JobDetail is everything the job view shows.
type JobDetail struct {
	Job         model.Job
	Score       model.Score
	ScoredAt    time.Time // zero when computed now (job not scored yet)
	GoneAt      time.Time
	Loop        []TrackReadiness // in model.LoopTracks order
	Application *model.Application
	Kit         string
}

// JobDetail loads a job with its score, readiness per loop track,
// application and application kit.
func (a *App) JobDetail(id string) (JobDetail, error) {
	var d JobDetail
	j, err := a.getJob(id)
	if err != nil {
		return d, err
	}
	d.Job = j
	if d.GoneAt, err = a.Store.GoneAt(j.ID); err != nil {
		return d, err
	}
	d.Score, d.ScoredAt, err = a.Store.GetScore(j.ID)
	if errors.Is(err, store.ErrNotFound) {
		d.Score, err = a.Evaluate(j)
	}
	if err != nil {
		return d, err
	}
	progress, err := a.Progress()
	if err != nil {
		return d, err
	}
	cw, err := a.CompanyWeights()
	if err != nil {
		return d, err
	}
	w := score.LoopWeights(j, cw[j.CompanyID])
	for _, id := range model.LoopTracks {
		d.Loop = append(d.Loop, TrackReadiness{Track: id, Name: a.TrackName(id), Weight: w[id], Progress: clamp01(progress[id])})
	}
	ap, err := a.Store.GetApplication(j.ID)
	switch {
	case err == nil:
		d.Application = &ap
	case !errors.Is(err, store.ErrNotFound):
		return d, err
	}
	d.Kit = pipeline.ApplicationKit(j, a.Profile, a.Profile.Links)
	return d, nil
}

// CoverLetter renders a cover letter template (short, standard or impact)
// for a job.
func (a *App) CoverLetter(jobID, template, why string) (string, error) {
	j, err := a.getJob(jobID)
	if err != nil {
		return "", err
	}
	tmpl, ok := pipeline.DefaultCoverLetters[template]
	if !ok {
		names := make([]string, 0, len(pipeline.DefaultCoverLetters))
		for n := range pipeline.DefaultCoverLetters {
			names = append(names, n)
		}
		slices.Sort(names)
		return "", fmt.Errorf("template desconhecido %q (use: %v)", template, names)
	}
	return pipeline.RenderCoverLetter(tmpl, pipeline.CoverVars{
		Company:    j.Company,
		Role:       j.Title,
		TopSkills:  pipeline.TopSkills(j, a.Profile, 3),
		WhyCompany: why,
	})
}

// Bands returns the salary bands of every job collected so far (gone jobs
// included: their salaries are still data), optionally for one family.
func (a *App) Bands(family string) ([]pipeline.Band, error) {
	f := store.JobFilter{IncludeGone: true}
	if family != "" {
		f.Families = []string{family}
	}
	jobs, err := a.Store.ListJobs(f)
	if err != nil {
		return nil, err
	}
	return pipeline.Bands(jobs), nil
}

// Metrics are the success metrics of plan section 16.
type Metrics struct {
	Funnel            pipeline.Funnel
	MedianTimeToApply time.Duration
	// AvgReadinessApplied is the mean readiness of the jobs that reached
	// applied; AppliedScored is how many of them had a score.
	AvgReadinessApplied float64
	AppliedScored       int

	EligibleYes, EligibleNo, EligibleUnknown int     // every job collected
	UnknownShare                             float64 // unknown / total
	NewEligibleWeek                          int     // feed jobs first seen in the last 7 days

	Companies, CompaniesWithATS  int
	SourcesHealthy, SourcesTotal int // enabled sources; healthy needs a good last run
}

// Metrics computes the success metrics.
func (a *App) Metrics() (Metrics, error) {
	var m Metrics
	apps, err := a.Store.ListApplications()
	if err != nil {
		return m, err
	}
	m.Funnel = pipeline.ComputeFunnel(apps)
	firstSeen := map[string]time.Time{}
	sum := 0
	for _, ap := range apps {
		applied := false
		for _, t := range ap.History {
			if t.To == model.StateApplied {
				applied = true
				break
			}
		}
		j, err := a.Store.GetJob(ap.JobID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return m, err
		}
		firstSeen[ap.JobID] = j.FirstSeen
		if !applied {
			continue
		}
		sc, _, err := a.Store.GetScore(j.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return m, err
		}
		sum += sc.Readiness
		m.AppliedScored++
	}
	if m.AppliedScored > 0 {
		m.AvgReadinessApplied = float64(sum) / float64(m.AppliedScored)
	}
	m.MedianTimeToApply = pipeline.MedianTimeToApply(apps, firstSeen)

	if m.EligibleYes, m.EligibleNo, m.EligibleUnknown, err = a.Store.EligibilityStats(time.Time{}); err != nil {
		return m, err
	}
	if total := m.EligibleYes + m.EligibleNo + m.EligibleUnknown; total > 0 {
		m.UnknownShare = float64(m.EligibleUnknown) / float64(total)
	}
	week, err := a.Store.Feed(store.FeedFilter{NewSince: a.now().Add(-7 * 24 * time.Hour), IncludeDismissed: true})
	if err != nil {
		return m, err
	}
	m.NewEligibleWeek = len(week)

	if m.Companies, err = a.Store.CountCompanies(store.AnyATS); err != nil {
		return m, err
	}
	if m.CompaniesWithATS, err = a.Store.CountCompanies(store.WithATS); err != nil {
		return m, err
	}
	health, err := a.Store.SourceHealth()
	if err != nil {
		return m, err
	}
	healthy := map[string]bool{}
	for _, h := range health {
		healthy[h.Source] = h.Healthy
	}
	for _, s := range a.Config.Sources {
		if !s.Enabled {
			continue
		}
		m.SourcesTotal++
		if healthy[s.Name] {
			m.SourcesHealthy++
		}
	}
	return m, nil
}
