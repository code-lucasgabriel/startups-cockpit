// Package pipeline tracks a job through the personal application pipeline
// (section 5.5 of the plan) and holds the closing helpers: follow-ups,
// metrics, salary bands, the currency calculator, the contract checklist and
// the application texts. Everything here is a pure function over model types;
// persistence lives in the store package.
package pipeline

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// ErrUnknownState is returned when a state is not one of model.State*.
var ErrUnknownState = errors.New("pipeline: unknown state")

// ErrInvalidTransition is returned when a move is not in the diagram.
var ErrInvalidTransition = errors.New("pipeline: invalid transition")

// transitions is the diagram of section 5.5. Terminal states map to nil.
var transitions = map[string][]string{
	model.StateNew:          {model.StateSaved, model.StateDismissed},
	model.StateSaved:        {model.StateApplied, model.StateDismissed},
	model.StateApplied:      {model.StateScreening, model.StateRejected, model.StateWithdrawn},
	model.StateScreening:    {model.StateInterviewing, model.StateRejected},
	model.StateInterviewing: {model.StateOffer, model.StateRejected, model.StateWithdrawn},
	model.StateOffer:        {model.StateAccepted, model.StateDeclined},
	model.StateAccepted:     nil,
	model.StateRejected:     nil,
	model.StateDeclined:     nil,
	model.StateWithdrawn:    nil,
	model.StateDismissed:    nil,
}

// States returns every known state, sorted.
func States() []string {
	out := make([]string, 0, len(transitions))
	for s := range transitions {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// IsKnown reports whether state is one of the pipeline states.
func IsKnown(state string) bool {
	_, ok := transitions[state]
	return ok
}

// IsTerminal reports whether state is a known state with no way out.
func IsTerminal(state string) bool {
	next, ok := transitions[state]
	return ok && len(next) == 0
}

// NextStates returns the states reachable from state in one move, sorted.
// Unknown and terminal states return nil.
func NextStates(state string) []string {
	next := transitions[state]
	if len(next) == 0 {
		return nil
	}
	out := slices.Clone(next)
	slices.Sort(out)
	return out
}

// CanTransition reports whether from → to is an edge of the diagram.
func CanTransition(from, to string) bool {
	return slices.Contains(transitions[from], to)
}

// NewApplication starts a job in state new, with the initial transition
// "" → new recorded in the history.
func NewApplication(jobID string, at time.Time) model.Application {
	return model.Application{
		JobID:   jobID,
		State:   model.StateNew,
		History: []model.Transition{{From: "", To: model.StateNew, At: at}},
	}
}

// Transition moves app to state to, appending the change to its history.
// It fails, leaving app untouched, when either state is unknown or the move
// is not in the diagram.
func Transition(app *model.Application, to string, at time.Time, note string) error {
	if !IsKnown(app.State) {
		return fmt.Errorf("%w: current %q", ErrUnknownState, app.State)
	}
	if !IsKnown(to) {
		return fmt.Errorf("%w: target %q", ErrUnknownState, to)
	}
	if !CanTransition(app.State, to) {
		return fmt.Errorf("%w: %s → %s (allowed: %v)", ErrInvalidTransition, app.State, to, NextStates(app.State))
	}
	app.History = append(app.History, model.Transition{From: app.State, To: to, At: at, Note: note})
	app.State = to
	return nil
}

// lastChange returns the time of the last recorded transition.
func lastChange(app model.Application) (time.Time, bool) {
	if len(app.History) == 0 {
		return time.Time{}, false
	}
	return app.History[len(app.History)-1].At, true
}
