package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// ManualSource marks companies added by hand (or by an assistant) with
// `cockpit company`.
const ManualSource = "manual"

// AddedCompany is what AddCompany did.
type AddedCompany struct {
	Company model.Company
	// Already is set when the board was already collected: by a config
	// slug or by a company in the registry. Nothing was stored.
	Already bool
	// Detected reports whether a Greenhouse, Lever or Ashby board was
	// found. Without one the company is stored but no job is collected
	// from it until detection finds a board.
	Detected bool
}

// AddCompany adds a company to the registry so the Greenhouse, Lever and
// Ashby sources collect its jobs. slug, when known (from the board URL),
// is tried first; then guesses from the name and domain.
func (a *App) AddCompany(ctx context.Context, name, domain, slug string) (AddedCompany, error) {
	var res AddedCompany
	name, domain, slug = strings.TrimSpace(name), strings.TrimSpace(domain), strings.ToLower(strings.TrimSpace(slug))
	id := normalize.Slugify(name)
	if id == "" {
		return res, errors.New("informe o nome da empresa")
	}
	c := model.Company{ID: id, Name: name, Domain: domain, ATSSlug: slug, Source: ManualSource}
	derr := collectors.DetectCompany(ctx, a.Client, &c, a.ATSBases())
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	res.Detected = derr == nil
	if !res.Detected {
		c.ATSSlug = ""
	}
	res.Company = c

	// Already collected?
	if res.Detected {
		for _, s := range a.Config.Sources {
			if s.Name == c.ATS && slices.Contains(s.Slugs, c.ATSSlug) {
				res.Already = true
				return res, nil
			}
		}
		known, err := a.Store.ListCompanies(store.WithATS)
		if err != nil {
			return res, err
		}
		if i := slices.IndexFunc(known, func(k model.Company) bool { return k.ATS == c.ATS && k.ATSSlug == c.ATSSlug }); i >= 0 {
			res.Company, res.Already = known[i], true
			return res, nil
		}
	}
	old, err := a.Store.GetCompany(id)
	switch {
	case err == nil:
		if old.ATS != "" {
			res.Company, res.Already = old, true
			return res, nil
		}
		// Known without a board: keep its tags and origin, add what was found.
		c.Tags, c.Source = old.Tags, old.Source
		if c.Domain == "" {
			c.Domain = old.Domain
		}
	case !errors.Is(err, store.ErrNotFound):
		return res, err
	}
	if err := a.Store.UpsertCompany(c); err != nil {
		return res, fmt.Errorf("adicionar empresa: %w", err)
	}
	res.Company = c
	return res, nil
}
