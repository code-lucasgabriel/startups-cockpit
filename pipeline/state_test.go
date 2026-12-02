package pipeline

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// diagram is section 5.5 written out independently of the implementation.
var diagram = map[[2]string]bool{
	{"new", "saved"}:              true,
	{"new", "dismissed"}:          true,
	{"saved", "applied"}:          true,
	{"saved", "dismissed"}:        true,
	{"applied", "screening"}:      true,
	{"applied", "rejected"}:       true,
	{"applied", "withdrawn"}:      true,
	{"screening", "interviewing"}: true,
	{"screening", "rejected"}:     true,
	{"interviewing", "offer"}:     true,
	{"interviewing", "rejected"}:  true,
	{"interviewing", "withdrawn"}: true,
	{"offer", "accepted"}:         true,
	{"offer", "declined"}:         true,
}

var allStates = []string{
	model.StateNew, model.StateSaved, model.StateDismissed, model.StateApplied,
	model.StateScreening, model.StateInterviewing, model.StateOffer,
	model.StateAccepted, model.StateRejected, model.StateDeclined, model.StateWithdrawn,
}

func TestStatesMatchModel(t *testing.T) {
	want := slices.Clone(allStates)
	slices.Sort(want)
	if got := States(); !slices.Equal(got, want) {
		t.Fatalf("States() = %v, want %v", got, want)
	}
}

func TestAllStatePairs(t *testing.T) {
	for _, from := range allStates {
		for _, to := range allStates {
			want := diagram[[2]string{from, to}]
			t.Run(from+"->"+to, func(t *testing.T) {
				if got := CanTransition(from, to); got != want {
					t.Fatalf("CanTransition = %v, want %v", got, want)
				}
				app := model.Application{JobID: "j", State: from, History: []model.Transition{{To: from, At: t0}}}
				at := t0.Add(time.Hour)
				err := Transition(&app, to, at, "n")
				if want {
					if err != nil {
						t.Fatalf("Transition: %v", err)
					}
					if app.State != to || len(app.History) != 2 {
						t.Fatalf("state %q history %d", app.State, len(app.History))
					}
					last := app.History[1]
					if last != (model.Transition{From: from, To: to, At: at, Note: "n"}) {
						t.Fatalf("last transition %+v", last)
					}
					return
				}
				if !errors.Is(err, ErrInvalidTransition) {
					t.Fatalf("err = %v, want ErrInvalidTransition", err)
				}
				if app.State != from || len(app.History) != 1 {
					t.Fatalf("app modified on error: %+v", app)
				}
			})
		}
	}
}

func TestUnknownStates(t *testing.T) {
	tests := []struct {
		name, from, to string
	}{
		{"unknown target", model.StateNew, "ghosted"},
		{"unknown current", "ghosted", model.StateSaved},
		{"empty current", "", model.StateNew},
		{"empty target", model.StateNew, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := model.Application{State: tt.from}
			if err := Transition(&app, tt.to, t0, ""); !errors.Is(err, ErrUnknownState) {
				t.Fatalf("err = %v, want ErrUnknownState", err)
			}
			if CanTransition(tt.from, tt.to) {
				t.Fatal("CanTransition = true")
			}
		})
	}
}

func TestIsTerminalAndNextStates(t *testing.T) {
	terminal := map[string]bool{"accepted": true, "rejected": true, "declined": true, "withdrawn": true, "dismissed": true}
	for _, s := range allStates {
		if got := IsTerminal(s); got != terminal[s] {
			t.Errorf("IsTerminal(%s) = %v", s, got)
		}
		var want []string
		for _, to := range allStates {
			if diagram[[2]string{s, to}] {
				want = append(want, to)
			}
		}
		slices.Sort(want)
		if got := NextStates(s); !slices.Equal(got, want) {
			t.Errorf("NextStates(%s) = %v, want %v", s, got, want)
		}
	}
	if IsTerminal("ghosted") || NextStates("ghosted") != nil || IsKnown("ghosted") {
		t.Error("unknown state treated as known")
	}
	// NextStates must not expose the internal slice.
	n := NextStates(model.StateApplied)
	n[0] = "x"
	if NextStates(model.StateApplied)[0] == "x" {
		t.Error("NextStates returned internal slice")
	}
}

func TestNewApplicationFullPath(t *testing.T) {
	app := NewApplication("job-1", t0)
	if app.JobID != "job-1" || app.State != model.StateNew {
		t.Fatalf("%+v", app)
	}
	if want := (model.Transition{From: "", To: "new", At: t0}); app.History[0] != want || len(app.History) != 1 {
		t.Fatalf("history %+v", app.History)
	}
	path := []string{"saved", "applied", "screening", "interviewing", "offer", "accepted"}
	for i, s := range path {
		if err := Transition(&app, s, t0.Add(time.Duration(i+1)*time.Hour), ""); err != nil {
			t.Fatal(err)
		}
	}
	if app.State != "accepted" || len(app.History) != 7 {
		t.Fatalf("%+v", app)
	}
}
