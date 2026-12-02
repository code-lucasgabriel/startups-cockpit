package web

import (
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/score"
)

// TestLiveDecisionIgnoresReadiness: the live decision comes from the
// stored fit and filters only, so practice never changes it, and it
// matches what the scorer stores.
func TestLiveDecisionIgnoresReadiness(t *testing.T) {
	job := model.Job{Family: model.FamilyPlatform}
	none := &live{}
	full := &live{progress: map[string]float64{
		model.TrackLiveCoding: 1, model.TrackSystemDesign: 1, model.TrackCodeReview: 1, model.TrackScreenings: 1, model.TrackEnglish: 1,
	}}
	for _, sc := range []model.Score{
		{Fit: 50}, {Fit: 35}, {Fit: 10}, {Fit: 80, VerifyLocation: true},
		{Fit: 90, HardFilterFails: []string{"eligibility: x"}},
	} {
		r0, _, d0 := none.readiness(job, sc)
		r1, _, d1 := full.readiness(job, sc)
		want := score.Decide(sc, profile.DefaultDecisionThresholds)
		if r0 != 0 || r1 != 100 || d0 != want || d1 != want {
			t.Errorf("fit %d: readiness %d/%d decisions %q/%q, want %q", sc.Fit, r0, r1, d0, d1, want)
		}
	}
	custom := &live{thresholds: profile.DecisionThresholds{ApplyNowFit: 60, ApplyFit: 40}}
	if _, _, d := custom.readiness(job, model.Score{Fit: 50}); d != score.DecisionApply {
		t.Errorf("custom thresholds: %q, want apply", d)
	}
}

// TestFeedDecisionsFollowConfig: the feed shows the decision of the
// configured thresholds, and the cluster counts "apply now" rows.
func TestFeedDecisionsFollowConfig(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/")
	mustContain(t, body, `class="decision d-apply-now">Aplicar agora</span>`)

	cfg := e.cfg
	cfg.Decision = profile.DecisionThresholds{ApplyNowFit: 100, ApplyFit: 100}
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: cfg, Tracks: e.trk, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h
	body = e.mustGet("/")
	mustContain(t, body, `class="decision d-ignore">Ignorar</span>`, `<div class="readout "><span class="r-num num">0</span><span class="r-label">aplicar agora</span>`)
	mustNotContain(t, body, "d-apply-now", `d-apply"`, "d-verify-then-apply")
}
