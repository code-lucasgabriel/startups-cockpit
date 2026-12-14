package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// atsSources are the collectors whose slugs also come from the company
// registry (companies with ats == source name).
var atsSources = []string{"greenhouse", "lever", "ashby"}

// SourceReport is what one source did in a collection.
type SourceReport struct {
	Source     string
	Found      int // raw jobs returned by the collector
	New        int // jobs stored for the first time
	Updated    int // jobs seen again
	Duplicates int // jobs merged into another source's job
	Gone       int // jobs of this source marked gone
	Companies  int // discoverers: companies discovered
	Detected   int // discoverers: companies whose ATS was detected now
	Startups   int // rounds: startups seen for the first time
	Err        error
}

// CollectReport summarizes a collection.
type CollectReport struct {
	Sources  []SourceReport
	Rescored int
}

// Failed returns the sources that ended with an error (partial or total).
func (r CollectReport) Failed() []SourceReport {
	var out []SourceReport
	for _, s := range r.Sources {
		if s.Err != nil {
			out = append(out, s)
		}
	}
	return out
}

// NewStartups is the number of startups with a recent round seen for the
// first time.
func (r CollectReport) NewStartups() int {
	n := 0
	for _, s := range r.Sources {
		n += s.Startups
	}
	return n
}

// NewJobs is the number of jobs stored for the first time. The practice
// source's new entries are solves, not jobs: see NewSolves.
func (r CollectReport) NewJobs() int {
	n := 0
	for _, s := range r.Sources {
		if s.Source != PracticeSource {
			n += s.New
		}
	}
	return n
}

// NewSolves is the number of solves imported from the practice accounts.
func (r CollectReport) NewSolves() int {
	n := 0
	for _, s := range r.Sources {
		if s.Source == PracticeSource {
			n += s.New
		}
	}
	return n
}

// UnknownSourceError is returned when a requested source is not a known
// collector or discoverer.
type UnknownSourceError struct{ Name string }

func (e *UnknownSourceError) Error() string {
	return fmt.Sprintf("fonte desconhecida %q (conhecidas: %s)", e.Name, strings.Join(KnownSources(), ", "))
}

// KnownSources lists every collector and discoverer name, sorted.
func KnownSources() []string {
	names := append(collectors.Names(), RoundsSource, PracticeSource)
	for _, d := range collectors.DiscovererNames() {
		if !slices.Contains(names, d) {
			names = append(names, d)
		}
	}
	slices.Sort(names)
	return names
}

func isKnownSource(name string) bool {
	return name == RoundsSource || name == PracticeSource || collectors.IsDiscoverer(name) || slices.Contains(collectors.Names(), name)
}

// selectSources returns the sources to run: every enabled config source, or
// the named ones (enabled or not; a name missing from the config runs with
// default settings). Discoverers come first so companies they detect are
// collected in the same run.
func (a *App) selectSources(names []string) ([]profile.Source, error) {
	var out []profile.Source
	if len(names) == 0 {
		for _, s := range a.Config.Sources {
			if s.Enabled && s.Name != PracticeSource {
				out = append(out, s)
			}
		}
		// The practice accounts are synced in every full collection once
		// one is connected; they need no config entry.
		ok, err := a.practiceConnected()
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, a.sourceConfig(PracticeSource))
		}
	} else {
		seen := map[string]bool{}
		for _, n := range names {
			n = strings.TrimSpace(n)
			if seen[n] {
				continue
			}
			seen[n] = true
			if !isKnownSource(n) {
				return nil, &UnknownSourceError{Name: n}
			}
			out = append(out, a.sourceConfig(n))
		}
	}
	slices.SortStableFunc(out, func(x, y profile.Source) int {
		dx, dy := runsFirst(x.Name), runsFirst(y.Name)
		switch {
		case dx && !dy:
			return -1
		case dy && !dx:
			return 1
		}
		return 0
	})
	return out, nil
}

// sourceConfig is the config entry of a source, or a default one when the
// config does not name it.
func (a *App) sourceConfig(name string) profile.Source {
	for _, s := range a.Config.Sources {
		if s.Name == name {
			return s
		}
	}
	return profile.Source{Name: name}
}

// Collect runs every enabled source (or the named ones), stores what they
// return and rescores. Each source gets a run record with its count and
// error, so one failing source never stops the others and shows up in
// SourceHealth. The returned error is for problems outside any one source
// (bad names, database, cancelled context).
func (a *App) Collect(ctx context.Context, sourceNames ...string) (CollectReport, error) {
	rep, err := a.Fetch(ctx, sourceNames...)
	if err != nil {
		return rep, err
	}
	n, err := a.Rescore()
	rep.Rescored = n
	return rep, err
}

// Fetch is Collect without the rescore: it runs the sources and stores what
// they return. It never reads the profile, so a caller that may replace the
// profile meanwhile can fetch without a lock and rescore under one.
func (a *App) Fetch(ctx context.Context, sourceNames ...string) (CollectReport, error) {
	var rep CollectReport
	srcs, err := a.selectSources(sourceNames)
	if err != nil {
		return rep, err
	}
	if err := a.fixFX(); err != nil {
		return rep, fmt.Errorf("fx: %w", err)
	}
	norm := normalize.New(a.Dicts, a.EffectiveConfig())
	for _, src := range srcs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		rep.Sources = append(rep.Sources, a.runSource(ctx, src, norm))
	}
	return rep, ctx.Err()
}

// Discover runs the enabled discoverer sources (YC when none is enabled):
// new companies go to the registry and a bounded number of companies
// without an ATS are probed.
func (a *App) Discover(ctx context.Context) (CollectReport, error) {
	var names []string
	for _, s := range a.Config.Sources {
		if s.Enabled && collectors.IsDiscoverer(s.Name) {
			names = append(names, s.Name)
		}
	}
	if len(names) == 0 {
		names = []string{"yc"}
	}
	return a.Collect(ctx, names...)
}

func (a *App) runSource(ctx context.Context, src profile.Source, norm *normalize.Normalizer) SourceReport {
	rep := SourceReport{Source: src.Name}
	runID, err := a.Store.StartRun(src.Name, a.now())
	if err != nil {
		rep.Err = err
		return rep
	}
	var found int
	switch {
	case src.Name == RoundsSource:
		rep, err = a.collectRounds(ctx, src)
		found = rep.Found
	case src.Name == PracticeSource:
		rep, err = a.syncPractice(ctx, src)
		found = rep.Found
	case collectors.IsDiscoverer(src.Name):
		rep, err = a.discover(ctx, src)
		found = rep.Companies
	default:
		rep, err = a.collectJobs(ctx, src, norm)
		found = rep.Found
	}
	rep.Source = src.Name
	rep.Err = err
	if ferr := a.Store.FinishRun(runID, a.now(), found, err); ferr != nil {
		rep.Err = errors.Join(rep.Err, ferr)
	}
	return rep
}

func (a *App) collectJobs(ctx context.Context, src profile.Source, norm *normalize.Normalizer) (SourceReport, error) {
	var rep SourceReport
	companies, err := a.Store.ListCompanies(store.AnyATS)
	if err != nil {
		return rep, err
	}
	src = withRegistrySlugs(src, companies)
	c, err := collectors.Build(src, a.Client)
	if err != nil {
		return rep, err
	}
	raws, fetchErr := c.Fetch(ctx)
	rep.Found = len(raws)

	idx := newCompanyIndex(companies)
	now := a.now()
	jobs := make([]model.Job, 0, len(raws))
	ids := make([]string, 0, len(raws))
	for _, r := range raws {
		if r.Source == "" {
			r.Source = src.Name
		}
		j := norm.Normalize(r, idx.lookup(r.Source, r.CompanySlug), now)
		jobs = append(jobs, j)
		ids = append(ids, j.ID)
	}
	if len(jobs) > 0 {
		res, err := a.Store.UpsertJobs(jobs, now)
		if err != nil {
			return rep, errors.Join(fetchErr, err)
		}
		rep.New, rep.Updated, rep.Duplicates = res.New, res.Updated, res.Duplicates
	}
	// Only a complete, non-empty fetch proves that missing jobs closed.
	if len(raws) > 0 && fetchErr == nil {
		n, err := a.Store.MarkGone(src.Name, ids, now)
		if err != nil {
			return rep, err
		}
		rep.Gone = n
	}
	return rep, fetchErr
}

// withRegistrySlugs adds to an ATS source the slugs of registry companies
// on that ATS.
func withRegistrySlugs(src profile.Source, companies []model.Company) profile.Source {
	if !slices.Contains(atsSources, src.Name) {
		return src
	}
	slugs := slices.Clone(src.Slugs)
	seen := map[string]bool{}
	for _, s := range slugs {
		seen[strings.ToLower(s)] = true
	}
	for _, c := range companies {
		s := strings.TrimSpace(c.ATSSlug)
		if c.ATS != src.Name || s == "" || seen[strings.ToLower(s)] {
			continue
		}
		seen[strings.ToLower(s)] = true
		slugs = append(slugs, s)
	}
	src.Slugs = slugs
	return src
}

type companyIndex struct {
	byATS map[string]*model.Company // "ats/slug"
	byID  map[string]*model.Company
}

func newCompanyIndex(cs []model.Company) companyIndex {
	idx := companyIndex{byATS: map[string]*model.Company{}, byID: map[string]*model.Company{}}
	for i := range cs {
		c := &cs[i]
		idx.byID[strings.ToLower(c.ID)] = c
		if c.ATS != "" && c.ATSSlug != "" {
			idx.byATS[c.ATS+"/"+strings.ToLower(c.ATSSlug)] = c
		}
	}
	return idx
}

// lookup finds the registry company of a raw job: by ATS slug first, then
// by company id.
func (x companyIndex) lookup(source, slug string) *model.Company {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return nil
	}
	if c, ok := x.byATS[source+"/"+slug]; ok {
		return c
	}
	return x.byID[slug]
}

func (a *App) discover(ctx context.Context, src profile.Source) (SourceReport, error) {
	var rep SourceReport
	d, err := collectors.BuildDiscoverer(src, a.Client)
	if err != nil {
		return rep, err
	}
	found, err := d.Discover(ctx)
	rep.Companies = len(found)
	if err != nil {
		return rep, err
	}
	existing, err := a.Store.ListCompanies(store.AnyATS)
	if err != nil {
		return rep, err
	}
	old := map[string]model.Company{}
	for _, c := range existing {
		old[c.ID] = c
	}
	for _, c := range found {
		// Keep what earlier runs learned: a detected ATS and a domain.
		if o, ok := old[c.ID]; ok {
			if c.ATS == "" {
				c.ATS, c.ATSSlug = o.ATS, o.ATSSlug
			}
			if c.Domain == "" {
				c.Domain = o.Domain
			}
		}
		if err := a.Store.UpsertCompany(c); err != nil {
			return rep, err
		}
	}
	limit := DefaultDetectLimit
	if v, err := strconv.Atoi(strings.TrimSpace(src.Params["detect_limit"])); err == nil && v >= 0 {
		limit = v
	}
	rep.Detected, err = a.DetectPending(ctx, limit)
	return rep, err
}

// ATSBases returns the ATS API bases used for detection: the base_url param
// of the greenhouse, lever and ashby sources, else the public defaults.
func (a *App) ATSBases() collectors.ATSBases {
	var b collectors.ATSBases
	for _, s := range a.Config.Sources {
		u := strings.TrimSpace(s.Params["base_url"])
		switch s.Name {
		case "greenhouse":
			b.Greenhouse = u
		case "lever":
			b.Lever = u
		case "ashby":
			b.Ashby = u
		}
	}
	return b
}

// DetectPending probes up to limit registry companies without a known ATS
// and stores the ones found. A company whose detection fails is skipped for
// DetectRetryAfter, so the same companies do not use up every run. It
// returns how many were detected; only database errors and a cancelled
// context are errors.
func (a *App) DetectPending(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	cands, err := a.Store.ListCompanies(store.WithoutATS)
	if err != nil {
		return 0, err
	}
	a.mu.Lock()
	st, err := a.loadState()
	a.mu.Unlock()
	if err != nil {
		return 0, err
	}
	bases := a.ATSBases()
	tried, detected := 0, 0
	defer func() {
		a.mu.Lock()
		_ = a.saveState()
		a.mu.Unlock()
	}()
	for _, c := range cands {
		if tried >= limit {
			break
		}
		now := a.now()
		a.mu.Lock()
		last, ok := st.DetectTried[c.ID]
		a.mu.Unlock()
		if ok && now.Sub(last) < DetectRetryAfter {
			continue
		}
		tried++
		err := collectors.DetectCompany(ctx, a.Client, &c, bases)
		if cerr := ctx.Err(); cerr != nil {
			return detected, cerr
		}
		a.mu.Lock()
		if err != nil {
			st.DetectTried[c.ID] = now.UTC()
		} else {
			delete(st.DetectTried, c.ID)
		}
		a.mu.Unlock()
		if err != nil {
			continue
		}
		if err := a.Store.UpsertCompany(c); err != nil {
			return detected, err
		}
		detected++
	}
	return detected, nil
}
