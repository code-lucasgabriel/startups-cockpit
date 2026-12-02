package score

import (
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestDecide(t *testing.T) {
	failed := []string{FilterEligibility + ": vaga não elegível do Brasil"}
	def := profile.DecisionThresholds{} // zero value: the defaults, 45 and 30
	custom := profile.DecisionThresholds{ApplyNowFit: 60, ApplyFit: 40}
	tests := []struct {
		name   string
		score  model.Score
		thresh profile.DecisionThresholds
		want   string
	}{
		{"high fit", model.Score{Fit: 90}, def, DecisionApplyNow},
		{"apply-now boundary", model.Score{Fit: 45}, def, DecisionApplyNow},
		{"just below apply-now", model.Score{Fit: 44}, def, DecisionApply},
		{"apply boundary", model.Score{Fit: 30}, def, DecisionApply},
		{"just below apply", model.Score{Fit: 29}, def, DecisionIgnore},
		{"zero fit", model.Score{Fit: 0}, def, DecisionIgnore},
		{"fit 100", model.Score{Fit: 100}, def, DecisionApplyNow},

		{"verify location, high fit", model.Score{Fit: 90, VerifyLocation: true}, def, DecisionVerifyThenApply},
		{"verify location, medium fit", model.Score{Fit: 30, VerifyLocation: true}, def, DecisionVerifyThenApply},
		{"verify location, low fit", model.Score{Fit: 29, VerifyLocation: true}, def, DecisionIgnore},

		{"failed filter, high fit", model.Score{Fit: 100, HardFilterFails: failed}, def, DecisionIgnore},
		{"failed filter and verify", model.Score{Fit: 90, VerifyLocation: true, HardFilterFails: failed}, def, DecisionIgnore},

		// Readiness never matters: no practice still says apply, full
		// practice never rescues a low fit.
		{"no readiness", model.Score{Fit: 50, Readiness: 0}, def, DecisionApplyNow},
		{"full readiness, low fit", model.Score{Fit: 10, Readiness: 100}, def, DecisionIgnore},

		{"custom apply-now boundary", model.Score{Fit: 60}, custom, DecisionApplyNow},
		{"custom just below apply-now", model.Score{Fit: 59}, custom, DecisionApply},
		{"custom apply boundary", model.Score{Fit: 40}, custom, DecisionApply},
		{"custom just below apply", model.Score{Fit: 39}, custom, DecisionIgnore},
		{"apply everything", model.Score{Fit: 0}, profile.DecisionThresholds{ApplyNowFit: 50}, DecisionApply},
		{"single band", model.Score{Fit: 40}, profile.DecisionThresholds{ApplyNowFit: 40, ApplyFit: 40}, DecisionApplyNow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Decide(tt.score, tt.thresh); got != tt.want {
				t.Errorf("Decide(fit %d, verify %v, fails %d, %+v) = %q, want %q",
					tt.score.Fit, tt.score.VerifyLocation, len(tt.score.HardFilterFails), tt.thresh, got, tt.want)
			}
		})
	}
}

func TestDecisionLabels(t *testing.T) {
	tests := []struct{ in, label, short string }{
		{DecisionApplyNow, "Aplicar agora", "aplicar agora"},
		{DecisionApply, "Aplicar se tiver tempo", "aplicar"},
		{DecisionVerifyThenApply, "Verificar local e aplicar", "verificar local"},
		{DecisionIgnore, "Ignorar", "ignorar"},
		{"other", "other", "other"},
	}
	for _, tt := range tests {
		if got := DecisionLabel(tt.in); got != tt.label {
			t.Errorf("DecisionLabel(%q) = %q, want %q", tt.in, got, tt.label)
		}
		if got := DecisionShort(tt.in); got != tt.short {
			t.Errorf("DecisionShort(%q) = %q, want %q", tt.in, got, tt.short)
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

	// No practice at all still says apply now: readiness is advice.
	s = Evaluate(exampleJob(), p, cfg, nil, nil)
	if s.Readiness != 0 || s.BiggestGap != model.TrackSystemDesign || s.Decision != DecisionApplyNow {
		t.Errorf("no progress: ready %d gap %q decision %q", s.Readiness, s.BiggestGap, s.Decision)
	}

	// The thresholds come from the config.
	strict := cfg
	strict.Decision = profile.DecisionThresholds{ApplyNowFit: 80, ApplyFit: 50}
	if s = Evaluate(exampleJob(), p, strict, nil, nil); s.Decision != DecisionApply {
		t.Errorf("strict thresholds: decision %q, want %q", s.Decision, DecisionApply)
	}

	unknown := exampleJob()
	unknown.BrazilEligible = model.EligibleUnknown
	if s = Evaluate(unknown, p, cfg, ready, nil); !s.Passed() || s.Decision != DecisionVerifyThenApply {
		t.Errorf("unknown location: passed %v decision %q", s.Passed(), s.Decision)
	}

	blocked := exampleJob()
	blocked.BrazilEligible = model.EligibleNo
	s = Evaluate(blocked, p, cfg, ready, nil)
	if s.Passed() || s.Decision != DecisionIgnore || s.Fit != 74 {
		t.Errorf("filtered job: passed %v decision %q fit %d", s.Passed(), s.Decision, s.Fit)
	}
}
