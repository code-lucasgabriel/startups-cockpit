package normalize

import (
	"slices"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestRenormalize(t *testing.T) {
	n := New(nil, profile.DefaultConfig())
	first := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	stored := model.Job{
		ID: "wwr:pinterest:1", CompanyID: "pinterest", Company: "Pinterest", Source: "wwr",
		Title:          "Software Engineer Intern 2027 (USA)",
		Location:       "Anywhere in the World",
		Description:    "Headquarters: San Francisco, CA, US; Remote, US\nThe minimum and maximum salary for this position is $8,250 - $11,000 monthly.",
		BrazilEligible: model.EligibleYes, EligibilityEvidence: "Location: Anywhere in the World",
		Tags:      []string{"engineering"},
		FirstSeen: first, LastSeen: first.Add(48 * time.Hour),
	}
	got := n.Renormalize(stored, true)
	if got.BrazilEligible != model.EligibleNo || got.Seniority != model.SeniorityIntern || got.Family != model.FamilyBackend {
		t.Errorf("fields not refreshed: %s %q %q", got.BrazilEligible, got.Seniority, got.Family)
	}
	if got.SalaryMinUSDYear != 99000 || got.SalaryMaxUSDYear != 132000 || got.Currency != "USD" {
		t.Errorf("salary = %d-%d %s, want 99000-132000 USD", got.SalaryMinUSDYear, got.SalaryMaxUSDYear, got.Currency)
	}
	if got.ID != stored.ID || !got.FirstSeen.Equal(first) || !got.LastSeen.Equal(stored.LastSeen) || !slices.Equal(got.Tags, stored.Tags) {
		t.Errorf("identity, dates or tags changed: %+v", got)
	}

	// No salary in the text: a believable stored salary (from the source's
	// structured fields) stays; an impossible one is dropped.
	kept := n.Renormalize(model.Job{Title: "Backend Engineer", Location: "Remote", SalaryMinUSDYear: 120000, SalaryMaxUSDYear: 150000, Currency: "USD"}, true)
	if kept.SalaryMinUSDYear != 120000 || kept.SalaryMaxUSDYear != 150000 {
		t.Errorf("plausible stored salary dropped: %d-%d", kept.SalaryMinUSDYear, kept.SalaryMaxUSDYear)
	}
	dropped := n.Renormalize(model.Job{Title: "Software Engineer - Backend", Location: "Asia", SalaryMinUSDYear: 3_000_000, SalaryMaxUSDYear: 5_000_000, Currency: "USD"}, true)
	if dropped.SalaryMinUSDYear != 0 || dropped.SalaryMaxUSDYear != 0 {
		t.Errorf("impossible stored salary kept: %d-%d", dropped.SalaryMinUSDYear, dropped.SalaryMaxUSDYear)
	}
	hourly := n.Renormalize(model.Job{Title: "Oncologist", SalaryMinUSDYear: 40, SalaryMaxUSDYear: 150, Currency: "USD"}, true)
	if hourly.SalaryMinUSDYear != 0 || hourly.SalaryMaxUSDYear != 0 {
		t.Errorf("hourly rate stored as yearly kept: %d-%d", hourly.SalaryMinUSDYear, hourly.SalaryMaxUSDYear)
	}
}
