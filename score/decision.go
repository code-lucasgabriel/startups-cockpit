package score

import (
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Decisions for a job. They depend on the hard filters, the location check
// and the fit only. Readiness is advice (what to study before the
// interview, shown next to the decision) and never a reason not to apply:
// applying is a volume and timing game, and a job closes long before the
// prep tracks are done.
const (
	DecisionApplyNow        = "apply_now"
	DecisionApply           = "apply"
	DecisionVerifyThenApply = "verify_then_apply"
	DecisionIgnore          = "ignore"
)

// Decide maps a score to a decision with the thresholds t (zero value:
// profile.DefaultDecisionThresholds):
//
//	failed a hard filter                          → ignore
//	fit < t.ApplyFit                              → ignore
//	passed, location unknown, fit ≥ t.ApplyFit    → verify_then_apply
//	passed, fit ≥ t.ApplyNowFit                   → apply_now
//	passed, t.ApplyFit ≤ fit < t.ApplyNowFit      → apply
//
// An unknown location wins over the fit band: the first thing to do with
// such a job is to check that it hires from Brazil, however good it is.
//
// The stored decision (Evaluate) and the one the UI and the CLI show are
// both computed here from the stored score, so they always agree.
func Decide(s model.Score, t profile.DecisionThresholds) string {
	t = t.OrDefault()
	switch {
	case !s.Passed() || s.Fit < t.ApplyFit:
		return DecisionIgnore
	case s.VerifyLocation:
		return DecisionVerifyThenApply
	case s.Fit >= t.ApplyNowFit:
		return DecisionApplyNow
	}
	return DecisionApply
}

// DecisionLabel returns the Portuguese label of a decision, or the input
// unchanged when it is unknown.
func DecisionLabel(decision string) string {
	switch decision {
	case DecisionApplyNow:
		return "Aplicar agora"
	case DecisionApply:
		return "Aplicar se tiver tempo"
	case DecisionVerifyThenApply:
		return "Verificar local e aplicar"
	case DecisionIgnore:
		return "Ignorar"
	}
	return decision
}

// DecisionShort is the decision label that fits a table column.
func DecisionShort(decision string) string {
	switch decision {
	case DecisionApplyNow:
		return "aplicar agora"
	case DecisionApply:
		return "aplicar"
	case DecisionVerifyThenApply:
		return "verificar local"
	case DecisionIgnore:
		return "ignorar"
	}
	return decision
}
