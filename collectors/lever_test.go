package collectors

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLeverFetchMapsPostings(t *testing.T) {
	srv := newATSFake(t, map[string]string{"/v0/postings/initech": "testdata/lever/initech.json"})
	l := &Lever{Client: testClient(), BaseURL: srv.URL, Slugs: []string{"ghost", "initech"}}
	jobs, err := l.Fetch(context.Background())

	var se *SlugError
	if !errors.As(err, &se) || se.Slug != "ghost" || !IsNotFound(err) {
		t.Fatalf("err = %v, want 404 SlugError for ghost", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3", len(jobs))
	}
	if !slices.Contains(srv.Hits(), "/v0/postings/initech?mode=json") {
		t.Errorf("hits = %v", srv.Hits())
	}

	sre := jobs[0]
	if sre.Source != "lever" || sre.ExternalID != "5c1f8e2a-1b3d-4e5f-8a9b-0c1d2e3f4a5b" ||
		sre.Company != "initech" || sre.CompanySlug != "initech" || sre.Title != "Site Reliability Engineer" {
		t.Errorf("identity = %+v", sre)
	}
	if sre.URL != "https://jobs.lever.co/initech/5c1f8e2a-1b3d-4e5f-8a9b-0c1d2e3f4a5b" {
		t.Errorf("url = %q", sre.URL)
	}
	if sre.Location != "Remote - LATAM; Remote - US" || !sre.Remote {
		t.Errorf("location = %q remote=%v", sre.Location, sre.Remote)
	}
	wantDesc := "Initech is hiring an SRE to keep our TPS pipeline running.\n\n" +
		"What you'll do\n- Run Terraform and Kubernetes\n- Be on call one week a month\n\n" +
		"Requirements\n- 5+ years with Linux\n- Fluent English\n\n" +
		"We are an equal opportunity employer."
	if sre.Description != wantDesc {
		t.Errorf("description =\n%s\nwant\n%s", sre.Description, wantDesc)
	}
	if sre.SalaryMin != 90000 || sre.SalaryMax != 120000 || sre.SalaryCurr != "USD" || sre.SalaryPeriod != "year" {
		t.Errorf("salary = %v-%v %s/%s", sre.SalaryMin, sre.SalaryMax, sre.SalaryCurr, sre.SalaryPeriod)
	}
	if sre.SalaryText != "Paid as a contractor in USD." {
		t.Errorf("salary text = %q", sre.SalaryText)
	}
	if !sre.PostedAt.Equal(time.UnixMilli(1764000000000)) || sre.PostedAt.Location() != time.UTC {
		t.Errorf("posted = %v", sre.PostedAt)
	}
	for k, v := range map[string]string{"commitment": "Full-time", "team": "Infrastructure", "department": "R&D", "workplace_type": "remote", "country": "BR"} {
		if sre.Extra[k] != v {
			t.Errorf("extra[%s] = %q, want %q", k, sre.Extra[k], v)
		}
	}

	fe := jobs[1]
	if fe.Remote || fe.Location != "Austin, TX" || fe.Description != "Build our customer portal." {
		t.Errorf("frontend = %+v", fe)
	}
	if fe.SalaryMin != 60 || fe.SalaryMax != 80 || fe.SalaryPeriod != "hour" {
		t.Errorf("hourly salary = %+v", fe)
	}

	sup := jobs[2]
	if !sup.Remote || sup.SalaryPeriod != "" || sup.SalaryMin != 0 || sup.Extra["salary_interval"] != "per-week-salary" {
		t.Errorf("weekly salary should stay unstructured: %+v", sup)
	}
}

func TestLeverSalaryPeriods(t *testing.T) {
	for interval, want := range map[string]string{"per-year-salary": "year", "per-month-salary": "month", "per-hour-wage": "hour"} {
		p := leverPosting{}
		p.SalaryRange = &struct {
			Min      float64 `json:"min"`
			Max      float64 `json:"max"`
			Currency string  `json:"currency"`
			Interval string  `json:"interval"`
		}{Min: 1, Max: 2, Currency: "brl", Interval: interval}
		r := leverToRaw(p, "x")
		if r.SalaryPeriod != want || r.SalaryCurr != "BRL" {
			t.Errorf("%s -> %q %q", interval, r.SalaryPeriod, r.SalaryCurr)
		}
	}
	if r := leverToRaw(leverPosting{}, "x"); !r.PostedAt.IsZero() || r.Extra != nil || r.SalaryPeriod != "" {
		t.Errorf("empty posting = %+v", r)
	}
}

func TestLeverBadJSONAndDefaults(t *testing.T) {
	srv := newATSFake(t, map[string]string{"/v0/postings/initech": `{"ok":true}`})
	l := &Lever{Client: testClient(), BaseURL: srv.URL, Slugs: []string{"initech"}}
	if _, err := l.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "decode postings") {
		t.Errorf("err = %v", err)
	}
	if (&Lever{}).base() != LeverBaseURL {
		t.Error("default base")
	}
}
