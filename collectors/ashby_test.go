package collectors

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestAshbyFetchMapsJobs(t *testing.T) {
	srv := newATSFake(t, map[string]string{"/posting-api/job-board/hooli": "testdata/ashby/hooli.json"})
	a := &Ashby{Client: testClient(), BaseURL: srv.URL, Slugs: []string{"hooli", "gone"}}
	jobs, err := a.Fetch(context.Background())

	var se *SlugError
	if !errors.As(err, &se) || se.Slug != "gone" || se.Source != "ashby" || !IsNotFound(err) {
		t.Fatalf("err = %v, want 404 SlugError for gone", err)
	}
	if !slices.Contains(srv.Hits(), "/posting-api/job-board/hooli?includeCompensation=true") {
		t.Errorf("hits = %v", srv.Hits())
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3 (unlisted skipped)", len(jobs))
	}
	for _, j := range jobs {
		if j.Title == "Internal Transfer Only" {
			t.Error("unlisted job was not skipped")
		}
	}

	de := jobs[0]
	if de.Source != "ashby" || de.ExternalID != "3f2a1b0c-9d8e-4f7a-b6c5-d4e3f2a1b0c9" || de.Company != "hooli" ||
		de.CompanySlug != "hooli" || de.Title != "Staff Data Engineer" {
		t.Errorf("identity = %+v", de)
	}
	if de.URL != "https://jobs.ashbyhq.com/hooli/3f2a1b0c-9d8e-4f7a-b6c5-d4e3f2a1b0c9" {
		t.Errorf("url = %q", de.URL)
	}
	if de.Location != "Remote - Brazil; Remote - Argentina" || !de.Remote {
		t.Errorf("location = %q remote=%v", de.Location, de.Remote)
	}
	if de.Description != "Build our lakehouse.\n\nWe use Spark and dbt." {
		t.Errorf("description = %q", de.Description)
	}
	if de.SalaryMin != 7000 || de.SalaryMax != 9000 || de.SalaryCurr != "USD" || de.SalaryPeriod != "month" {
		t.Errorf("salary = %v-%v %s/%s", de.SalaryMin, de.SalaryMax, de.SalaryCurr, de.SalaryPeriod)
	}
	if de.SalaryText != "$7K – $9K • Offers Equity" {
		t.Errorf("salary text = %q", de.SalaryText)
	}
	if want := time.Date(2026, 11, 10, 18, 30, 0, 0, time.UTC); !de.PostedAt.Equal(want) {
		t.Errorf("posted = %v", de.PostedAt)
	}
	for k, v := range map[string]string{"department": "Engineering", "team": "Data Platform", "employment_type": "FullTime", "workplace_type": "Remote"} {
		if de.Extra[k] != v {
			t.Errorf("extra[%s] = %q, want %q", k, de.Extra[k], v)
		}
	}

	be := jobs[1]
	if be.Remote || be.Location != "New York, NY" {
		t.Errorf("backend location = %q remote=%v", be.Location, be.Remote)
	}
	if !strings.Contains(be.Description, "Python & Postgres.") || !strings.Contains(be.Description, "- 3 days in office") ||
		strings.Contains(be.Description, "<") {
		t.Errorf("html description = %q", be.Description)
	}
	if be.SalaryMin != 150000 || be.SalaryMax != 190000 || be.SalaryCurr != "USD" || be.SalaryPeriod != "year" ||
		be.SalaryText != "$150K - $190K" {
		t.Errorf("backend salary = %+v", be)
	}

	qa := jobs[2]
	if !qa.Remote || !qa.PostedAt.IsZero() || qa.SalaryPeriod != "hour" || qa.SalaryMin != 30 || qa.SalaryMax != 0 {
		t.Errorf("qa = %+v", qa)
	}
}

func TestAshbySalaryComponents(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		name  string
		comps []ashbyComponent
		want  model.RawJob
	}{
		{"year", []ashbyComponent{{CompensationType: "Salary", Interval: "1 YEAR", CurrencyCode: "eur", MinValue: f(1), MaxValue: f(2)}},
			model.RawJob{SalaryMin: 1, SalaryMax: 2, SalaryCurr: "EUR", SalaryPeriod: "year"}},
		{"max only", []ashbyComponent{{CompensationType: "Salary", Interval: "1 MONTH", CurrencyCode: "BRL", MaxValue: f(20000)}},
			model.RawJob{SalaryMax: 20000, SalaryCurr: "BRL", SalaryPeriod: "month"}},
		{"skip equity and unknown interval", []ashbyComponent{
			{CompensationType: "EquityPercentage", Interval: "NONE", MinValue: f(0.1)},
			{CompensationType: "Salary", Interval: "1 WEEK", CurrencyCode: "USD", MinValue: f(1000)},
			{CompensationType: "Salary", Interval: "1 YEAR", CurrencyCode: "USD"},
			{CompensationType: "Salary", Interval: "1 HOUR", CurrencyCode: "USD", MinValue: f(50), MaxValue: f(70)},
		}, model.RawJob{SalaryMin: 50, SalaryMax: 70, SalaryCurr: "USD", SalaryPeriod: "hour"}},
		{"none", nil, model.RawJob{}},
	} {
		var r model.RawJob
		ashbySalary(&r, tc.comps)
		if r.SalaryMin != tc.want.SalaryMin || r.SalaryMax != tc.want.SalaryMax ||
			r.SalaryCurr != tc.want.SalaryCurr || r.SalaryPeriod != tc.want.SalaryPeriod {
			t.Errorf("%s: got %+v", tc.name, r)
		}
	}
}

func TestAshbyBadJSONAndDefaults(t *testing.T) {
	srv := newATSFake(t, map[string]string{"/posting-api/job-board/hooli": `[]`})
	a := &Ashby{Client: testClient(), BaseURL: srv.URL, Slugs: []string{"hooli"}}
	if _, err := a.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "decode job board") {
		t.Errorf("err = %v", err)
	}
	if (&Ashby{}).base() != AshbyBaseURL {
		t.Error("default base")
	}
}
