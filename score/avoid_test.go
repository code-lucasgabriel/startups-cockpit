package score

import (
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestAvoidSkillsLowersFit(t *testing.T) {
	p := loadExampleProfile(t)
	base := Fit(exampleJob(), p, profile.DefaultConfig())
	baseSkills := comp(t, base, ComponentSkills)

	// One avoided required skill (terraform) and one nice one (Rust, any case).
	p.AvoidSkills = []string{"terraform", "Rust", "java"}
	s := Fit(exampleJob(), p, profile.DefaultConfig())
	sk := comp(t, s, ComponentSkills)
	want := max(baseSkills.Value-avoidPenaltyRequired-avoidPenaltyNice, 0)
	if !near(sk.Value, want) {
		t.Errorf("skills = %.4f, want %.4f", sk.Value, want)
	}
	if s.Fit >= base.Fit {
		t.Errorf("fit = %d, want below %d", s.Fit, base.Fit)
	}
	if !strings.Contains(sk.Detail, "evita terraform, rust: −0.75") {
		t.Errorf("detail = %q", sk.Detail)
	}
	if !strings.Contains(s.Breakdown.Summary, "Evita: terraform, rust.") {
		t.Errorf("summary = %q", s.Breakdown.Summary)
	}
}

func TestAvoidSkillsFloorAndNoMatch(t *testing.T) {
	p := loadExampleProfile(t)
	p.AvoidSkills = []string{"go", "kubernetes", "postgresql"}
	sk := comp(t, Fit(exampleJob(), p, profile.DefaultConfig()), ComponentSkills)
	if sk.Value != 0 {
		t.Errorf("skills = %v, want clamped to 0", sk.Value)
	}

	// Avoided skills the job does not ask for change nothing.
	p.AvoidSkills = []string{"php"}
	got := Fit(exampleJob(), p, profile.DefaultConfig())
	p.AvoidSkills = nil
	if want := Fit(exampleJob(), p, profile.DefaultConfig()); got.Fit != want.Fit ||
		comp(t, got, ComponentSkills).Detail != comp(t, want, ComponentSkills).Detail {
		t.Errorf("unrelated avoid changed the score: %d vs %d", got.Fit, want.Fit)
	}
}
