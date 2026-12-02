package score

import (
	"math"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func sum(m map[string]float64) float64 {
	var s float64
	for _, v := range m {
		s += v
	}
	return s
}

func TestLoopWeightsFamilyRows(t *testing.T) {
	tests := []struct {
		name      string
		job       model.Job
		live, sys float64
	}{
		{"platform", model.Job{Family: model.FamilyPlatform}, 0.25, 0.35},
		{"infra", model.Job{Family: model.FamilyInfra}, 0.25, 0.35},
		{"devtools uses platform", model.Job{Family: model.FamilyDevtools}, 0.25, 0.35},
		{"backend", model.Job{Family: model.FamilyBackend}, 0.35, 0.25},
		{"frontend", model.Job{Family: model.FamilyFrontend}, 0.35, 0.15},
		{"data", model.Job{Family: model.FamilyData}, 0.30, 0.25},
		{"web3", model.Job{Family: model.FamilyWeb3}, 0.30, 0.30},
		{"mobile uses backend", model.Job{Family: model.FamilyMobile}, 0.35, 0.25},
		{"unknown uses backend", model.Job{}, 0.35, 0.25},
		{"junior overrides family", model.Job{Family: model.FamilyPlatform, Seniority: model.SeniorityJunior}, 0.45, 0.10},
		{"intern overrides family", model.Job{Family: model.FamilyData, Seniority: model.SeniorityIntern}, 0.45, 0.10},
		{"mid keeps family", model.Job{Family: model.FamilyPlatform, Seniority: model.SeniorityMid}, 0.25, 0.35},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := LoopWeights(tt.job, nil)
			if len(w) != len(model.LoopTracks) || !near(sum(w), 1) {
				t.Fatalf("weights = %v", w)
			}
			if !near(w[model.TrackLiveCoding], tt.live) || !near(w[model.TrackSystemDesign], tt.sys) {
				t.Errorf("live=%v sys=%v, want %v %v", w[model.TrackLiveCoding], w[model.TrackSystemDesign], tt.live, tt.sys)
			}
		})
	}
}

func TestLoopWeightsRowsSumToOne(t *testing.T) {
	for _, r := range []map[string]float64{rowPlatform, rowBackend, rowFrontend, rowData, rowWeb3, rowJunior} {
		if !near(sum(r), 1) {
			t.Errorf("row %v sums to %v", r, sum(r))
		}
	}
}

func TestLoopWeightsRowIsNotMutated(t *testing.T) {
	job := model.Job{Family: model.FamilyPlatform, InterviewHints: []string{model.TrackCodeReview}}
	LoopWeights(job, nil)
	if rowPlatform[model.TrackCodeReview] != 0.10 {
		t.Fatalf("family row mutated: %v", rowPlatform)
	}
}

func TestLoopWeightsCompanyAndHints(t *testing.T) {
	t.Run("company overrides and normalizes", func(t *testing.T) {
		job := model.Job{Family: model.FamilyPlatform, InterviewHints: []string{model.TrackEnglish}}
		w := LoopWeights(job, map[string]float64{model.TrackSystemDesign: 3, model.TrackLiveCoding: 1, "star": 5})
		if !near(w[model.TrackSystemDesign], 0.75) || !near(w[model.TrackLiveCoding], 0.25) || w[model.TrackEnglish] != 0 {
			t.Errorf("weights = %v", w)
		}
		if _, ok := w["star"]; ok {
			t.Errorf("non-loop track kept: %v", w)
		}
	})
	t.Run("company with nothing positive is ignored", func(t *testing.T) {
		w := LoopWeights(model.Job{Family: model.FamilyPlatform}, map[string]float64{model.TrackEnglish: 0, "star": 1, model.TrackCodeReview: -1})
		if !near(w[model.TrackSystemDesign], 0.35) {
			t.Errorf("weights = %v", w)
		}
	})
	t.Run("hints boost and renormalize", func(t *testing.T) {
		job := model.Job{Family: model.FamilyPlatform, InterviewHints: []string{model.TrackSystemDesign, "take-home", model.TrackSystemDesign}}
		w := LoopWeights(job, nil)
		if !near(w[model.TrackSystemDesign], 0.50/1.15) || !near(w[model.TrackLiveCoding], 0.25/1.15) || !near(sum(w), 1) {
			t.Errorf("weights = %v", w)
		}
	})
	t.Run("two hints", func(t *testing.T) {
		job := model.Job{Family: model.FamilyBackend, InterviewHints: []string{model.TrackCodeReview, model.TrackLiveCoding}}
		w := LoopWeights(job, nil)
		if !near(w[model.TrackCodeReview], 0.25/1.30) || !near(w[model.TrackLiveCoding], 0.50/1.30) {
			t.Errorf("weights = %v", w)
		}
	})
	t.Run("unknown hints ignored", func(t *testing.T) {
		w := LoopWeights(model.Job{Family: model.FamilyBackend, InterviewHints: []string{"pair programming"}}, nil)
		if !near(w[model.TrackLiveCoding], 0.35) {
			t.Errorf("weights = %v", w)
		}
	})
}

func TestReadiness(t *testing.T) {
	platform := model.Job{Family: model.FamilyPlatform}
	tests := []struct {
		name     string
		job      model.Job
		progress map[string]float64
		company  map[string]float64
		want     int
		gap      string
	}{
		{name: "no progress", job: platform, want: 0, gap: model.TrackSystemDesign},
		{name: "full progress", job: platform, progress: map[string]float64{
			model.TrackLiveCoding: 1, model.TrackSystemDesign: 1, model.TrackCodeReview: 1, model.TrackScreenings: 1, model.TrackEnglish: 1,
		}, want: 100, gap: ""},
		{name: "mixed", job: platform, progress: map[string]float64{
			model.TrackLiveCoding: 0.8, model.TrackSystemDesign: 0.2, model.TrackCodeReview: 0.5, model.TrackScreenings: 1, model.TrackEnglish: 1,
		}, want: 62, gap: model.TrackSystemDesign},
		{name: "clamped and NaN", job: platform, progress: map[string]float64{
			model.TrackLiveCoding: 2, model.TrackSystemDesign: 1.5, model.TrackCodeReview: -1, model.TrackScreenings: math.NaN(), model.TrackEnglish: 1,
		}, want: 75, gap: model.TrackScreenings},
		{name: "tie broken by LoopTracks order", job: platform, progress: map[string]float64{
			model.TrackLiveCoding: 1, model.TrackSystemDesign: 1, model.TrackCodeReview: 1,
		}, want: 70, gap: model.TrackScreenings},
		{name: "company weights", job: platform, company: map[string]float64{model.TrackCodeReview: 1},
			progress: map[string]float64{model.TrackCodeReview: 0.6}, want: 60, gap: model.TrackCodeReview},
		{name: "junior row", job: model.Job{Family: model.FamilyPlatform, Seniority: model.SeniorityJunior},
			progress: map[string]float64{model.TrackSystemDesign: 1}, want: 10, gap: model.TrackLiveCoding},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gap := Readiness(tt.job, tt.progress, tt.company)
			if got != tt.want || gap != tt.gap {
				t.Errorf("Readiness = %d, %q; want %d, %q", got, gap, tt.want, tt.gap)
			}
		})
	}
}

func TestDecide(t *testing.T) {
	tests := []struct {
		fit, ready int
		want       string
	}{
		{70, 60, DecisionApplyNow},
		{100, 100, DecisionApplyNow},
		{70, 59, DecisionPrepareThenApply},
		{95, 0, DecisionPrepareThenApply},
		{69, 60, DecisionApplyIfFast},
		{0, 100, DecisionApplyIfFast},
		{69, 59, DecisionIgnore},
		{0, 0, DecisionIgnore},
	}
	for _, tt := range tests {
		if got := Decide(tt.fit, tt.ready); got != tt.want {
			t.Errorf("Decide(%d, %d) = %q, want %q", tt.fit, tt.ready, got, tt.want)
		}
	}
}

func TestDecisionLabel(t *testing.T) {
	tests := map[string]string{
		DecisionApplyNow:         "Aplicar agora",
		DecisionPrepareThenApply: "Preparar a lacuna e aplicar em até 2 semanas",
		DecisionApplyIfFast:      "Aplicar se a vaga sumir rápido do mercado",
		DecisionIgnore:           "Ignorar ou salvar como referência",
		"other":                  "other",
	}
	for in, want := range tests {
		if got := DecisionLabel(in); got != want {
			t.Errorf("DecisionLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEvaluate(t *testing.T) {
	p := loadExampleProfile(t)
	cfg := profile.DefaultConfig()
	ready := map[string]float64{
		model.TrackLiveCoding: 0.8, model.TrackSystemDesign: 0.3, model.TrackCodeReview: 0.7, model.TrackScreenings: 0.9, model.TrackEnglish: 1,
	}

	s := Evaluate(exampleJob(), p, cfg, ready, nil)
	// 0.25·0.8 + 0.35·0.3 + 0.10·0.7 + 0.15·0.9 + 0.15·1 = 0.66
	if s.Fit != 74 || s.Readiness != 66 || s.BiggestGap != model.TrackSystemDesign || s.Decision != DecisionApplyNow {
		t.Errorf("score = fit %d ready %d gap %q decision %q", s.Fit, s.Readiness, s.BiggestGap, s.Decision)
	}

	s = Evaluate(exampleJob(), p, cfg, nil, nil)
	if s.Readiness != 0 || s.Decision != DecisionPrepareThenApply {
		t.Errorf("no progress: ready %d decision %q", s.Readiness, s.Decision)
	}

	blocked := exampleJob()
	blocked.BrazilEligible = model.EligibleNo
	s = Evaluate(blocked, p, cfg, ready, nil)
	if s.Passed() || s.Decision != DecisionIgnore || s.Fit != 74 {
		t.Errorf("filtered job: passed %v decision %q fit %d", s.Passed(), s.Decision, s.Fit)
	}
}
