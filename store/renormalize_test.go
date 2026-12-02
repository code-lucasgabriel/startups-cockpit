package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestUpdateNormalizedKeepsEverythingElse(t *testing.T) {
	s := openMem(t)
	j := job("wwr:acme:1", "acme", "Software Engineer Intern (USA)", "https://example.com/1")
	j.Tags, j.Description = []string{"yc"}, "desc"
	j.Currency, j.SalaryMinUSDYear, j.SalaryMaxUSDYear = "USD", 3_000_000, 5_000_000
	_, err := s.UpsertJobs([]model.Job{j}, t0)
	must(t, err)
	t1 := t0.Add(48 * time.Hour)
	_, err = s.UpsertJobs([]model.Job{j}, t1)
	must(t, err)
	_, err = s.MarkGone("greenhouse", []string{"other"}, t1.Add(time.Hour))
	must(t, err)
	app := model.Application{JobID: j.ID, State: model.StateSaved, Notes: "ask about visa"}
	must(t, s.SaveApplication(app, t1))
	before, err := s.GetJob(j.ID)
	must(t, err)

	fixed := before
	fixed.BrazilEligible, fixed.EligibilityEvidence = model.EligibleNo, "Title: Software Engineer Intern (USA)"
	fixed.Family, fixed.Seniority, fixed.ContractType = model.FamilyBackend, model.SeniorityIntern, model.ContractContractor
	fixed.Currency, fixed.SalaryMinUSDYear, fixed.SalaryMaxUSDYear = "INR", 0, 0
	fixed.SkillsRequired, fixed.SkillsNice, fixed.InterviewHints = []string{"go"}, []string{"rust"}, []string{"take-home"}
	// Fields outside the rules must not be written even if they differ.
	changedElsewhere := fixed
	changedElsewhere.Title, changedElsewhere.Tags, changedElsewhere.FirstSeen = "other", nil, t1

	n, err := s.UpdateNormalized([]model.Job{changedElsewhere, {ID: "missing"}})
	must(t, err)
	if n != 1 {
		t.Fatalf("updated %d jobs, want 1", n)
	}
	got, err := s.GetJob(j.ID)
	must(t, err)
	if !reflect.DeepEqual(got, fixed) {
		t.Fatalf("got  %+v\nwant %+v", got, fixed)
	}
	gone, err := s.GoneAt(j.ID)
	must(t, err)
	if gone.IsZero() {
		t.Error("gone_at was cleared")
	}
	a, err := s.GetApplication(j.ID)
	must(t, err)
	if a.State != model.StateSaved || a.Notes != "ask about visa" {
		t.Errorf("application changed: %+v", a)
	}
}
