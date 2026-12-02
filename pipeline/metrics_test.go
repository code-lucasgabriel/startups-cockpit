package pipeline

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestRecordInterview(t *testing.T) {
	a := NewApplication("j", t0)
	if err := RecordInterview(&a, model.TrackLiveCoding, model.TrackSystemDesign); err != nil {
		t.Fatal(err)
	}
	if err := RecordInterview(&a, model.TrackSystemDesign); err != nil {
		t.Fatal(err)
	}
	err := RecordInterview(&a, model.TrackEnglish, "whiteboard", model.TrackSTAR)
	if err == nil || !strings.Contains(err.Error(), "whiteboard") || !strings.Contains(err.Error(), "star") {
		t.Fatalf("err = %v", err)
	}
	want := []string{"live_coding", "system_design", "system_design"}
	if !reflect.DeepEqual(a.InterviewLog, want) {
		t.Fatalf("log = %v, want %v (nothing appended on error)", a.InterviewLog, want)
	}
}

func TestCompanyLoopWeights(t *testing.T) {
	apps := []model.Application{
		{JobID: "acme-1", InterviewLog: []string{"live_coding", "system_design", "system_design"}},
		{JobID: "acme-2", InterviewLog: []string{"system_design", "english"}},
		{JobID: "beta-1", InterviewLog: []string{"code_review"}},
		{JobID: "beta-2"}, // no log
		{JobID: "orphan", InterviewLog: []string{"live_coding"}}, // job unknown
		{JobID: "gamma-1", InterviewLog: []string{"bogus"}},      // invalid only
		{JobID: "empty-co", InterviewLog: []string{"english"}},   // empty company id
	}
	jobCompany := map[string]string{"acme-1": "acme", "acme-2": "acme", "beta-1": "beta", "beta-2": "beta", "gamma-1": "gamma", "empty-co": ""}
	got := CompanyLoopWeights(apps, jobCompany)
	if len(got) != 2 {
		t.Fatalf("companies = %v", got)
	}
	acme := got["acme"]
	wantAcme := map[string]float64{"live_coding": 0.2, "system_design": 0.6, "english": 0.2}
	if len(acme) != len(wantAcme) {
		t.Fatalf("acme = %v", acme)
	}
	sum := 0.0
	for k, v := range wantAcme {
		if !approx(acme[k], v) {
			t.Errorf("acme[%s] = %v, want %v", k, acme[k], v)
		}
		sum += acme[k]
	}
	if !approx(sum, 1) {
		t.Errorf("sum = %v", sum)
	}
	if !reflect.DeepEqual(got["beta"], map[string]float64{"code_review": 1}) {
		t.Errorf("beta = %v", got["beta"])
	}
}

func TestComputeFunnel(t *testing.T) {
	apps := []model.Application{
		app("new", t0),
		app("saved-dismissed", t0, "saved", "dismissed"),
		app("applied-rejected", t0, "saved", "applied", "rejected"),
		app("screening-rejected", t0, "saved", "applied", "screening", "rejected"),
		app("interview-withdrawn", t0, "saved", "applied", "screening", "interviewing", "withdrawn"),
		app("accepted", t0, "saved", "applied", "screening", "interviewing", "offer", "accepted"),
		app("declined", t0, "saved", "applied", "screening", "interviewing", "offer", "declined"),
		app("new-dismissed", t0, "dismissed"),
	}
	f := ComputeFunnel(apps)
	got := [...]int{f.Total, f.Saved, f.Applied, f.Screening, f.Interviewing, f.Offer, f.Accepted, f.Rejected, f.Withdrawn, f.Declined, f.Dismissed}
	want := [...]int{8, 6, 5, 4, 3, 2, 1, 2, 1, 1, 2}
	if got != want {
		t.Fatalf("counts = %v, want %v", got, want)
	}
	if !approx(f.ResponseRate, 0.8) {
		t.Errorf("response rate = %v", f.ResponseRate)
	}
	wantConv := []StageConversion{
		{"saved", "applied", 5.0 / 6},
		{"applied", "screening", 0.8},
		{"screening", "interviewing", 0.75},
		{"interviewing", "offer", 2.0 / 3},
		{"offer", "accepted", 0.5},
	}
	if len(f.Conversion) != len(wantConv) {
		t.Fatalf("conversion = %+v", f.Conversion)
	}
	for i, w := range wantConv {
		c := f.Conversion[i]
		if c.From != w.From || c.To != w.To || !approx(c.Rate, w.Rate) {
			t.Errorf("conversion[%d] = %+v, want %+v", i, c, w)
		}
	}
}

func TestComputeFunnelEdgeCases(t *testing.T) {
	f := ComputeFunnel(nil)
	if f.Total != 0 || f.ResponseRate != 0 || len(f.Conversion) != 5 {
		t.Fatalf("%+v", f)
	}
	for _, c := range f.Conversion {
		if c.Rate != 0 {
			t.Fatalf("%+v", c)
		}
	}
	// Imported app with no history: the current state still counts.
	f = ComputeFunnel([]model.Application{{JobID: "x", State: model.StateInterviewing}})
	if f.Saved != 1 || f.Applied != 1 || f.Screening != 1 || f.Interviewing != 1 || f.Offer != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestMedianTimeToApply(t *testing.T) {
	applied := func(id string, seenToApply time.Duration) model.Application {
		a := NewApplication(id, t0)
		_ = Transition(&a, "saved", t0, "")
		_ = Transition(&a, "applied", t0.Add(seenToApply), "")
		return a
	}
	tests := []struct {
		name string
		apps []model.Application
		seen map[string]time.Time
		want time.Duration
	}{
		{"no data", nil, nil, 0},
		{
			"odd count",
			[]model.Application{applied("a", 1*day), applied("b", 3*day), applied("c", 2*day)},
			map[string]time.Time{"a": t0, "b": t0, "c": t0},
			2 * day,
		},
		{
			"even count averages middle",
			[]model.Application{applied("a", 1*day), applied("b", 4*day)},
			map[string]time.Time{"a": t0, "b": t0},
			60 * time.Hour,
		},
		{
			"skips unseen, zero seen and never applied; clamps negative",
			[]model.Application{applied("a", 0), applied("b", 5*day), applied("c", day), app("d", t0, "saved")},
			map[string]time.Time{"a": t0.Add(day), "c": {}, "d": t0},
			0, // a: applied before first seen → 0; b skipped (unseen); c zero time; d never applied
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MedianTimeToApply(tt.apps, tt.seen); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
