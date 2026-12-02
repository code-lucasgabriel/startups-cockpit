package collectors

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewJobicy(t *testing.T) {
	if _, err := NewJobicy(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	c, err := NewJobicy(profile.Source{}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	j := c.(*Jobicy)
	if j.Name() != "jobicy" || j.BaseURL != "https://jobicy.com" || j.Geo != "brazil" ||
		j.Industries != jobicyDefaultIndustries || j.Tag != "" || j.MaxPages != 5 {
		t.Errorf("defaults = %+v", j)
	}
	c, err = NewJobicy(profile.Source{Params: map[string]string{
		"geo": " Brazil, LATAM ,", "industry": "engineering", "tag": " golang ", "max_pages": "2",
	}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	j = c.(*Jobicy)
	if j.Geo != "brazil,latam" || j.Industries != "engineering" || j.Tag != "golang" || j.MaxPages != 2 {
		t.Errorf("params = %+v", j)
	}
}

func TestJobicyFetch(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{
		"/api/jobs?count=100&geo=brazil&industry=engineering":                "jobicy/page1.json",
		"/api/jobs?count=100&cursor=CURSOR2&geo=brazil&industry=engineering": "jobicy/page2.json",
	})
	j := &Jobicy{Client: testClient(), BaseURL: srv.URL, Geo: "brazil", Industries: "engineering", MaxPages: 5}
	jobs, err := j.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := seen(); len(got) != 2 {
		t.Errorf("requests = %v", got)
	}
	// page2 repeats the Wellhub job: it is kept once.
	if len(jobs) != 3 {
		t.Fatalf("jobs = %d", len(jobs))
	}
	tests := []struct {
		name  string
		want  map[string]any
		tags  []string
		extra map[string]string
		at    time.Time
		elig  model.Eligibility
	}{
		{
			name: "salary",
			want: map[string]any{
				"Source": "jobicy", "ExternalID": "165497", "Company": "GoFasti", "CompanySlug": "gofasti",
				"Title": "1207 - QA Automation", "URL": "https://jobicy.com/jobs/165497-1207-qa-automation",
				"Location": "LATAM", "Remote": true,
				"SalaryMin": 2300.0, "SalaryMax": 2800.0, "SalaryCurr": "USD", "SalaryPeriod": "month",
			},
			tags:  []string{"qa & testing"},
			extra: map[string]string{"job_type": "contract"},
			at:    time.Date(2026, 12, 2, 14, 16, 57, 0, time.UTC),
			elig:  model.EligibleYes,
		},
		{
			name: "brazil",
			want: map[string]any{
				"ExternalID": "165201", "Company": "Wellhub", "CompanySlug": "wellhub",
				"Title": "Senior Software Engineer | CX Tech", "Location": "Brazil", "SalaryPeriod": "", "SalaryMin": 0.0,
				"Description": "Your wellbeing, our mission. Join a company shaping a healthier world.\n\nGET TO KNOW US\n\nAt Wellhub",
			},
			tags:  []string{"software engineering"},
			extra: map[string]string{"job_type": "part-time", "level": "Senior"},
			at:    time.Date(2026, 12, 1, 9, 49, 36, 0, time.UTC),
			elig:  model.EligibleYes,
		},
		{
			name: "multi-region",
			want: map[string]any{
				"ExternalID": "158296", "Company": "Canonical", "CompanySlug": "canonical-ltd",
				"Location":    "EMEA, LATAM, Canada, USA",
				"Description": "Canonical is a leading provider of open source software & operating systems to the global enterprise.\n\n- Go\n- Linux",
			},
			tags:  []string{"software engineering"},
			extra: map[string]string{"job_type": "full-time"},
			at:    time.Date(2026, 12, 2, 3, 15, 45, 0, time.UTC),
			elig:  model.EligibleYes,
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := jobs[i]
			boardCheck(t, r, tt.want)
			if !reflect.DeepEqual(r.Tags, tt.tags) || !reflect.DeepEqual(r.Extra, tt.extra) || !r.PostedAt.Equal(tt.at) {
				t.Errorf("tags=%v extra=%v at=%v", r.Tags, r.Extra, r.PostedAt)
			}
			// The location text alone must let normalize decide eligibility.
			if got, why := normalize.Eligibility(r.Title, r.Location, "", r.Remote); got != tt.elig {
				t.Errorf("eligibility(%q) = %v (%s), want %v", r.Location, got, why, tt.elig)
			}
		})
	}
}

func TestJobicyMaxPages(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/api/jobs": "jobicy/page1.json"})
	j := &Jobicy{Client: testClient(), BaseURL: srv.URL, Geo: "brazil", Tag: "go", MaxPages: 1}
	jobs, err := j.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := seen(); len(got) != 1 || got[0] != "/api/jobs?count=100&geo=brazil&tag=go" {
		t.Errorf("requests = %v", got)
	}
	if len(jobs) != 2 {
		t.Errorf("jobs = %d", len(jobs))
	}
}

func TestMapJobicySalary(t *testing.T) {
	r := mapJobicy(jobicyJob{ID: "1", CompanyName: "Acme &amp; Co", JobTitle: "Dev &amp; Ops",
		SalaryMin: 100, SalaryCurrency: "usd", SalaryPeriod: "weekly"})
	if r.SalaryPeriod != "" || r.SalaryMin != 0 || r.Extra["salary_period"] != "weekly" {
		t.Errorf("unknown period: %+v", r)
	}
	if r.Company != "Acme & Co" || r.CompanySlug != "acme-co" || r.Title != "Dev & Ops" {
		t.Errorf("names: %q %q %q", r.Company, r.CompanySlug, r.Title)
	}
	r = mapJobicy(jobicyJob{ID: "2", SalaryMax: 90000, SalaryCurrency: "usd", SalaryPeriod: "Yearly"})
	if r.SalaryPeriod != "year" || r.SalaryMax != 90000 || r.SalaryCurr != "USD" || r.Extra != nil {
		t.Errorf("yearly: %+v", r)
	}
}

func TestJobicyErrors(t *testing.T) {
	j := &Jobicy{Client: testClient(), BaseURL: boardStatusServer(t, 404, "").URL}
	if _, err := j.Fetch(context.Background()); !IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	j.BaseURL = boardStatusServer(t, 200, "{").URL
	if _, err := j.Fetch(context.Background()); err == nil {
		t.Error("bad json should fail")
	}
}
