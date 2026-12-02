package score

// Decisions from the fit × readiness matrix (section 8.5).
const (
	DecisionApplyNow         = "apply_now"
	DecisionPrepareThenApply = "prepare_then_apply"
	DecisionApplyIfFast      = "apply_if_fast"
	DecisionIgnore           = "ignore"
)

// Thresholds of the decision matrix.
const (
	FitThreshold       = 70
	ReadinessThreshold = 60
)

// Decide maps fit and readiness to a decision:
//
//	fit ≥ 70, readiness ≥ 60 → apply_now
//	fit ≥ 70, readiness < 60 → prepare_then_apply
//	fit < 70, readiness ≥ 60 → apply_if_fast
//	fit < 70, readiness < 60 → ignore
func Decide(fit, readiness int) string {
	goodFit, ready := fit >= FitThreshold, readiness >= ReadinessThreshold
	switch {
	case goodFit && ready:
		return DecisionApplyNow
	case goodFit:
		return DecisionPrepareThenApply
	case ready:
		return DecisionApplyIfFast
	}
	return DecisionIgnore
}

// DecisionLabel returns the Portuguese label of a decision, or the input
// unchanged when it is unknown.
func DecisionLabel(decision string) string {
	switch decision {
	case DecisionApplyNow:
		return "Aplicar agora"
	case DecisionPrepareThenApply:
		return "Preparar a lacuna e aplicar em até 2 semanas"
	case DecisionApplyIfFast:
		return "Aplicar se a vaga sumir rápido do mercado"
	case DecisionIgnore:
		return "Ignorar ou salvar como referência"
	}
	return decision
}
