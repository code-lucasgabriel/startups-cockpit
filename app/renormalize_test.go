package app

import (
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestRenormalizeFixesStoredJobsAndKeepsTheRest(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	intern := job("wwr:pinterest:1", "pinterest", "Software Engineer Intern 2027 (USA)", "backend")
	intern.Source, intern.Location, intern.Tags = "wwr", "Anywhere in the World", []string{"engineering"}
	intern.Description = "Headquarters: San Francisco, CA, US\nThe salary for this position is $8,250 - $11,000 monthly."
	intern.SalaryMinUSDYear, intern.SalaryMaxUSDYear = 3_000_000, 5_000_000
	other := job("greenhouse:acme:2", "acme", "Backend Engineer", "backend")
	other.Source, other.Location = "greenhouse", "Remote - Brazil"
	other.SalaryMinUSDYear, other.SalaryMaxUSDYear = 120_000, 150_000
	if _, err := a.Store.UpsertJobs([]model.Job{intern, other}, a.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Rescore(); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.SaveApplication(model.Application{JobID: intern.ID, State: model.StateSaved, Notes: "n"}, a.Now()); err != nil {
		t.Fatal(err)
	}
	first := a.Now()
	clk.Advance(72 * time.Hour)

	updated, rescored, err := a.Renormalize()
	if err != nil || updated != 2 || rescored != 2 {
		t.Fatalf("Renormalize = %d, %d, %v; want 2, 2", updated, rescored, err)
	}
	got, err := a.Store.GetJob(intern.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BrazilEligible != model.EligibleNo || got.Seniority != model.SeniorityIntern {
		t.Errorf("rules not applied: %s %q", got.BrazilEligible, got.Seniority)
	}
	if got.SalaryMinUSDYear != 99_000 || got.SalaryMaxUSDYear != 132_000 {
		t.Errorf("salary = %d-%d, want 99000-132000", got.SalaryMinUSDYear, got.SalaryMaxUSDYear)
	}
	if !got.FirstSeen.Equal(first) || len(got.Tags) != 1 {
		t.Errorf("first seen or tags changed: %v %v", got.FirstSeen, got.Tags)
	}
	app, err := a.Store.GetApplication(intern.ID)
	if err != nil || app.Notes != "n" || app.State != model.StateSaved {
		t.Errorf("application lost: %+v, %v", app, err)
	}
	kept, err := a.Store.GetJob(other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if kept.BrazilEligible != model.EligibleYes || kept.SalaryMinUSDYear != 120_000 {
		t.Errorf("other job = %s %d", kept.BrazilEligible, kept.SalaryMinUSDYear)
	}
}

func TestStoredRemote(t *testing.T) {
	for _, c := range []struct {
		src, loc string
		want     bool
	}{
		{"wwr", "Anywhere", true}, {"greenhouse", "Remote - US", true}, {"gupy", "Remoto", true},
		{"greenhouse", "New York, NY", false}, {"hn", "", false},
	} {
		if got := storedRemote(model.Job{Source: c.src, Location: c.loc}); got != c.want {
			t.Errorf("storedRemote(%q, %q) = %v", c.src, c.loc, got)
		}
	}
}
