package collectors

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewWWR(t *testing.T) {
	if _, err := NewWWR(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	c, err := NewWWR(profile.Source{Params: map[string]string{
		"feed":     "https://example.com/a.rss, ",
		"category": "remote-back-end-programming-jobs,remote-devops-sysadmin-jobs",
	}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	w := c.(*WWR)
	want := []string{
		"https://example.com/a.rss",
		"https://weworkremotely.com/categories/remote-back-end-programming-jobs.rss",
		"https://weworkremotely.com/categories/remote-devops-sysadmin-jobs.rss",
	}
	if w.Name() != "wwr" || !reflect.DeepEqual(w.Feeds, want) {
		t.Errorf("feeds = %v", w.Feeds)
	}
}

func TestWWRFetchDefaultFeed(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/remote-jobs.rss": "wwr/remote-jobs.rss"})
	w := &WWR{Client: testClient(), BaseURL: srv.URL}
	jobs, err := w.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 || len(seen()) != 1 {
		t.Fatalf("jobs=%d requests=%v", len(jobs), seen())
	}
	tests := []struct {
		name  string
		want  map[string]any
		tags  []string
		extra map[string]string
		at    time.Time
	}{
		{
			name: "full item",
			want: map[string]any{
				"Source": "wwr", "ExternalID": "https://weworkremotely.com/remote-jobs/theta-health-senior-backend-engineer",
				"Company": "Theta Health", "CompanySlug": "theta-health", "Title": "Senior Backend Engineer",
				"URL":      "https://weworkremotely.com/remote-jobs/theta-health-senior-backend-engineer",
				"Location": "Anywhere in the World; Anywhere", "Remote": true,
				"Description": "Headquarters: Remote\nWe use Go & Postgres.",
			},
			tags:  []string{"back-end programming"},
			extra: map[string]string{"attribution": "We Work Remotely", "job_type": "Full-Time"},
			at:    time.Date(2024, 12, 2, 10, 30, 0, 0, time.UTC),
		},
		{
			name: "colon in role, empty link, CDATA",
			want: map[string]any{
				"Company": "Iota Co", "Title": "Staff Engineer: Platform", "Location": "Latin America Only",
				"URL": "https://weworkremotely.com/remote-jobs/iota-co-staff-engineer-platform", "Description": "Platform team",
			},
			tags:  []string{"devops and sysadmin"},
			extra: map[string]string{"attribution": "We Work Remotely", "job_type": "Contract"},
			at:    time.Date(2024, 12, 1, 8, 0, 0, 0, time.UTC),
		},
		{
			name: "no company, no guid",
			want: map[string]any{
				"Company": "", "CompanySlug": "", "Title": "Untitled role", "Location": "",
				"ExternalID": "https://weworkremotely.com/remote-jobs/untitled",
			},
			extra: map[string]string{"attribution": "We Work Remotely"},
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j := jobs[i]
			boardCheck(t, j, tt.want)
			if !reflect.DeepEqual(j.Tags, tt.tags) || !reflect.DeepEqual(j.Extra, tt.extra) || !j.PostedAt.Equal(tt.at) {
				t.Errorf("tags=%v extra=%v at=%v", j.Tags, j.Extra, j.PostedAt)
			}
		})
	}
}

func TestWWRFetchCategoryFeedsDedup(t *testing.T) {
	srv, _ := boardServer(t, map[string]string{
		"/remote-jobs.rss":        "wwr/remote-jobs.rss",
		"/categories/backend.rss": "wwr/backend.rss",
	})
	w := &WWR{Client: testClient(), Feeds: []string{srv.URL + "/remote-jobs.rss", srv.URL + "/categories/backend.rss"}}
	jobs, err := w.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 4 || jobs[3].Company != "Kappa" || jobs[3].Location != "USA Only" {
		t.Fatalf("jobs = %+v", jobs)
	}
}

func TestWWRErrors(t *testing.T) {
	w := &WWR{Client: testClient(), BaseURL: boardStatusServer(t, 404, "").URL}
	if _, err := w.Fetch(context.Background()); !IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	w.BaseURL = boardStatusServer(t, 200, "<rss><channel><item>").URL
	if _, err := w.Fetch(context.Background()); err == nil {
		t.Error("truncated xml should fail")
	}
}

func TestSplitWWRTitle(t *testing.T) {
	tests := []struct{ in, company, role string }{
		{"Acme: Go Dev", "Acme", "Go Dev"},
		{"  Acme Inc :  Senior: Platform ", "Acme Inc", "Senior: Platform"},
		{"Just a role", "", "Just a role"},
		{"", "", ""},
	}
	for _, tt := range tests {
		c, r := splitWWRTitle(tt.in)
		if c != tt.company || r != tt.role {
			t.Errorf("%q = (%q, %q)", tt.in, c, r)
		}
	}
}
