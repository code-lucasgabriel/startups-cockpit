package app

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
)

// ParseJobJSON reads a job from JSON in any of three shapes:
//
//   - a normalized model.Job (has "brazil_eligible", "company_id",
//     "skills_required" or "family");
//   - a model.RawJob (has "external_id", "description", "location" or
//     "salary_text"), which is normalized first;
//   - {"raw": RawJob, "company": Company}, the normalizer's test fixtures.
//
// It reports whether the input was raw.
func (a *App) ParseJobJSON(b []byte) (model.Job, bool, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return model.Job{}, false, fmt.Errorf("job JSON: %w", err)
	}
	has := func(ks ...string) bool {
		for _, k := range ks {
			if _, ok := keys[k]; ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("raw"):
		var w struct {
			Raw     model.RawJob   `json:"raw"`
			Company *model.Company `json:"company"`
		}
		if err := json.Unmarshal(b, &w); err != nil {
			return model.Job{}, true, fmt.Errorf("raw job JSON: %w", err)
		}
		return a.normalizeRaw(w.Raw, w.Company), true, nil
	case has("brazil_eligible", "company_id", "skills_required", "skills_nice", "family", "seniority"):
		var j model.Job
		if err := json.Unmarshal(b, &j); err != nil {
			return j, false, fmt.Errorf("job JSON: %w", err)
		}
		if j.BrazilEligible == "" {
			j.BrazilEligible = model.EligibleUnknown
		}
		return j, false, nil
	case has("external_id", "description", "location", "salary_text", "company_slug"):
		var r model.RawJob
		if err := json.Unmarshal(b, &r); err != nil {
			return model.Job{}, true, fmt.Errorf("raw job JSON: %w", err)
		}
		return a.normalizeRaw(r, nil), true, nil
	}
	return model.Job{}, false, fmt.Errorf("job JSON: neither a Job nor a RawJob (no known fields)")
}

func (a *App) normalizeRaw(r model.RawJob, c *model.Company) model.Job {
	return normalize.New(a.Dicts, a.EffectiveConfig()).Normalize(r, c, a.now())
}

// ScoreFile scores the job in a JSON file (see ParseJobJSON) against the
// profile. It needs no database: without a store, readiness uses zero
// progress. This is the phase 0 command `cockpit score job.json`.
func (a *App) ScoreFile(path string) (model.Job, model.Score, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return model.Job{}, model.Score{}, err
	}
	j, _, err := a.ParseJobJSON(b)
	if err != nil {
		return j, model.Score{}, fmt.Errorf("%s: %w", path, err)
	}
	sc, err := a.Evaluate(j)
	return j, sc, err
}
