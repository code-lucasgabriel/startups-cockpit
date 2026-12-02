package pipeline

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

const day = 24 * time.Hour

// app builds an application whose history goes through states, one day
// apart, starting at start.
func app(id string, start time.Time, states ...string) model.Application {
	a := NewApplication(id, start)
	for i, s := range states {
		if err := Transition(&a, s, start.Add(time.Duration(i+1)*day), ""); err != nil {
			panic(err)
		}
	}
	return a
}

func TestFollowUps(t *testing.T) {
	now := t0.Add(30 * day)
	apps := []model.Application{
		app("applied-old", t0, "saved", "applied"),                                             // last change t0+2d → 28 days
		app("applied-recent", now.Add(-5*day), "saved", "applied"),                             // last change now-3d
		app("screening", t0.Add(10*day), "saved", "applied", "screening"),                      // t0+13d → 17 days
		app("interviewing", t0.Add(5*day), "saved", "applied", "screening", "interviewing"),    // t0+9d → 21
		app("offer", t0.Add(15*day), "saved", "applied", "screening", "interviewing", "offer"), // t0+20d → 10
		app("rejected", t0, "saved", "applied", "rejected"),                                    // terminal
		app("saved", t0, "saved"),                                                              // not waiting on company
		{JobID: "no-history", State: model.StateApplied},
	}
	got := FollowUps(apps, now, 0)
	var ids []string
	for _, f := range got {
		ids = append(ids, f.JobID)
	}
	// Sorted oldest first by last transition time.
	want := []string{"applied-old", "interviewing", "screening", "offer"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	if got[0].DaysWaiting != 28 || !got[0].Since.Equal(t0.Add(2*day)) || got[0].State != model.StateApplied {
		t.Fatalf("first = %+v", got[0])
	}
	if !strings.Contains(got[0].Message, "28 dias") || !strings.Contains(got[0].Message, "aplicada") {
		t.Fatalf("message %q", got[0].Message)
	}
	if got[3].DaysWaiting != 10 || !strings.Contains(got[3].Message, "com oferta") {
		t.Fatalf("offer = %+v", got[3])
	}
}

func TestFollowUpsThreshold(t *testing.T) {
	a := app("a", t0, "saved", "applied") // last change t0+2d
	last := t0.Add(2 * day)
	tests := []struct {
		name  string
		now   time.Time
		after time.Duration
		want  int
	}{
		{"exactly 7 days is not late", last.Add(7 * day), 0, 0},
		{"just over 7 days", last.Add(7*day + time.Minute), 0, 1},
		{"custom 3 days", last.Add(4 * day), 3 * day, 1},
		{"custom 10 days not reached", last.Add(9 * day), 10 * day, 0},
		{"negative uses default", last.Add(8 * day), -time.Hour, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FollowUps([]model.Application{a}, tt.now, tt.after); len(got) != tt.want {
				t.Fatalf("got %d follow-ups, want %d", len(got), tt.want)
			}
		})
	}
}

func TestFollowUpsTieBreakByJobID(t *testing.T) {
	a := app("b", t0, "saved", "applied")
	b := app("a", t0, "saved", "applied")
	got := FollowUps([]model.Application{a, b}, t0.Add(20*day), 0)
	if len(got) != 2 || got[0].JobID != "a" || got[1].JobID != "b" {
		t.Fatalf("%+v", got)
	}
}
