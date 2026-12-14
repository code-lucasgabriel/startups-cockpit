package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/practice"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// PracticeSource is the source that reads the solved problems of the
// connected practice accounts. It runs with every full collection once an
// account is connected, and on its own with `cockpit collect practice`.
const PracticeSource = "practice"

// PracticeEvery is how often the practice accounts are synced: often, so a
// problem solved shows up soon. A sync after the first reads only what is
// new, a couple of requests per account.
const PracticeEvery = 15 * time.Minute

// practiceConnected reports whether any practice account is connected.
func (a *App) practiceConnected() (bool, error) {
	accts, err := a.Store.ListPracticeAccounts()
	if err != nil {
		return false, err
	}
	for _, ac := range accts {
		if ac.Connected() {
			return true, nil
		}
	}
	return false, nil
}

// practiceBases reads the sites' base URLs from the practice source's
// params (leetcode_url, codeforces_url, cses_url), for tests.
func (a *App) practiceBases() practice.Bases {
	var b practice.Bases
	for _, s := range a.Config.Sources {
		if s.Name != PracticeSource {
			continue
		}
		b.LeetCode = strings.TrimSpace(s.Params["leetcode_url"])
		b.Codeforces = strings.TrimSpace(s.Params["codeforces_url"])
		b.CSES = strings.TrimSpace(s.Params["cses_url"])
	}
	return b
}

// syncPractice reads every connected account. LeetCode solves of NeetCode
// 150 problems become live coding evidence, one per day each was accepted;
// totals and ratings feed the breadth score. One failing account does not
// stop the others. Found is the number of accounts synced; New is the
// evidence added.
func (a *App) syncPractice(ctx context.Context, _ profile.Source) (SourceReport, error) {
	var rep SourceReport
	accts, err := a.Store.ListPracticeAccounts()
	if err != nil {
		return rep, err
	}
	want := map[string]bool{}
	titles := map[string]string{}
	if lc := a.Tracks[model.TrackLiveCoding]; lc != nil {
		for _, it := range lc.Items {
			want[it.ID] = true
			titles[it.ID] = it.Title
		}
	}
	var errs []error
	for _, ac := range accts {
		if !ac.Connected() {
			continue
		}
		known, err := a.Store.ImportedItems(ac.Platform, model.TrackLiveCoding)
		if err != nil {
			return rep, err
		}
		res, serr := practice.Sync(ctx, a.Client, a.practiceBases(), ac, want, known)
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		// Dates read before an error are still real solves: keep them.
		var es []model.Evidence
		for slug, times := range res.Accepted {
			for _, t := range times {
				es = append(es, model.Evidence{TrackID: model.TrackLiveCoding, ItemID: slug, At: t,
					Source: ac.Platform, Note: "aceito no " + practice.Label(ac.Platform)})
			}
		}
		n, err := a.Store.MergeImported(es)
		if err != nil {
			return rep, err
		}
		rep.New += n
		if err := a.Store.RecordPracticeSync(ac.Platform, a.now(), res.Solved, res.Points, res.Rating, res.Handle, serr); err != nil {
			return rep, err
		}
		if serr != nil {
			errs = append(errs, serr)
			continue
		}
		rep.Found++
	}
	if len(errs) > 0 {
		return rep, fmt.Errorf("prática: %w", errors.Join(errs...))
	}
	return rep, nil
}

// applyPractice blends the accounts' breadth into the track progress.
func (a *App) applyPractice(progress map[string]float64) error {
	if a.Store == nil {
		return nil
	}
	accts, err := a.Store.ListPracticeAccounts()
	if err != nil {
		return err
	}
	practice.Apply(progress, accts)
	return nil
}
