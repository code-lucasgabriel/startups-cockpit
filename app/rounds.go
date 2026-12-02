package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/rounds"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// RoundsSource is the source that finds startups with a recent round in the
// news and reads the contacts on their sites (see package rounds).
const RoundsSource = "rounds"

// DefaultCheckLimit is how many startup sites a rounds run reads when the
// source sets no check_limit param.
const DefaultCheckLimit = 30

// RecheckAfter is how long a startup's contacts are trusted before its site
// is read again.
const RecheckAfter = 14 * 24 * time.Hour

// runsFirst: sources that add companies to the registry run before the job
// collectors, so the companies they find are collected in the same run.
func runsFirst(name string) bool {
	return collectors.IsDiscoverer(name) || name == RoundsSource
}

func roundsSearch(src profile.Source, c *collectors.Client) *rounds.Search {
	s := &rounds.Search{Client: c, BaseURL: strings.TrimSpace(src.Params["base_url"])}
	s.Funds = splitParam(src.Params["funds"])
	s.Stages = splitParam(strings.ToLower(src.Params["stages"]))
	s.Queries = splitParam(src.Params["queries"])
	if d, err := strconv.Atoi(strings.TrimSpace(src.Params["days"])); err == nil && d > 0 {
		s.Days = d
	}
	return s
}

func splitParam(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// probeClient is the client used on startup sites: one try per URL, a short
// timeout, since most guessed domains do not exist.
func (a *App) probeClient() *collectors.Client {
	ua := "startups-cockpit"
	if a.Client != nil && a.Client.UserAgent != "" {
		ua = a.Client.UserAgent
	}
	c := collectors.NewClient(ua)
	c.MaxRetries = 0
	c.HTTP.Timeout = 10 * time.Second
	if a.Client != nil && a.Client.HTTP != nil {
		c.HTTP.Transport = a.Client.HTTP.Transport // nil: the default; tests keep their own
	}
	return c
}

// collectRounds searches the news for rounds, stores the startups and reads
// the sites of up to check_limit of them.
func (a *App) collectRounds(ctx context.Context, src profile.Source) (SourceReport, error) {
	var rep SourceReport
	found, errs := roundsSearch(src, a.Client).Find(ctx)
	rep.Found = len(found)
	now := a.now()
	for _, r := range found {
		r.FirstSeen = now
		isNew, err := a.Store.SaveRound(r)
		if err != nil {
			return rep, err
		}
		if isNew {
			rep.Startups++
		}
	}
	limit := DefaultCheckLimit
	if v, err := strconv.Atoi(strings.TrimSpace(src.Params["check_limit"])); err == nil && v >= 0 {
		limit = v
	}
	todo, err := a.Store.StartupsToCheck(now.Add(-RecheckAfter), limit)
	if err != nil {
		return rep, err
	}
	probe := a.probeClient()
	for _, st := range todo {
		if ctx.Err() != nil {
			break
		}
		st = a.checkStartup(ctx, probe, st)
		if err := a.Store.PutStartup(st); err != nil {
			return rep, err
		}
		rep.Companies++
		if st.ATS != "" && st.ATS != "gupy" {
			rep.Detected++
		}
	}
	if ctx.Err() != nil {
		return rep, ctx.Err()
	}
	// A failed query is only an error when nothing at all came back.
	if len(found) == 0 && len(errs) > 0 {
		return rep, errors.Join(errs...)
	}
	return rep, nil
}

// CheckStartup reads one startup's site again (after the user set its
// domain, for instance) and stores what it found.
func (a *App) CheckStartup(ctx context.Context, id string) (model.Startup, error) {
	st, err := a.Store.GetStartup(id)
	if err != nil {
		return st, err
	}
	st = a.checkStartup(ctx, a.probeClient(), st)
	return st, a.Store.PutStartup(st)
}

// checkStartup finds the startup's domain when unknown, then its contacts.
// A startup whose job board is Greenhouse, Lever or Ashby goes to the
// company registry, so its jobs reach the feed.
func (a *App) checkStartup(ctx context.Context, c *collectors.Client, st model.Startup) model.Startup {
	st.CheckedAt, st.CheckError = a.now(), ""
	if st.Domain == "" {
		host, br, err := rounds.ResolveDomain(ctx, c, st.Name)
		if err != nil {
			st.CheckError = err.Error()
			return st
		}
		st.Domain, st.DomainSure = host, br
		st.Brazil = st.Brazil || br
	}
	f, err := rounds.FindContacts(ctx, c, st.Domain)
	if err != nil {
		st.CheckError = "site não respondeu: " + err.Error()
		return st
	}
	st.Emails, st.CareersURL, st.LinkedIn = f.Emails, f.CareersURL, f.LinkedIn
	if f.ATS != "" {
		st.ATS, st.ATSSlug = f.ATS, f.ATSSlug
	}
	if st.ATS == "greenhouse" || st.ATS == "lever" || st.ATS == "ashby" {
		co := model.Company{ID: st.ID, Name: st.Name, Domain: st.Domain, ATS: st.ATS, ATSSlug: st.ATSSlug,
			Tags: []string{"rodada-recente", st.Stage}, Source: RoundsSource}
		if existing, err := a.Store.ListCompanies(store.AnyATS); err == nil {
			for _, e := range existing {
				if e.ATS == co.ATS && e.ATSSlug == co.ATSSlug {
					return st // already monitored
				}
			}
		}
		if err := a.Store.UpsertCompany(co); err != nil {
			st.CheckError = err.Error()
		}
	}
	return st
}
