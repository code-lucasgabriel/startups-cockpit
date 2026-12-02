package collectors

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewRemotive(t *testing.T) {
	if _, err := NewRemotive(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	c, err := NewRemotive(profile.Source{Params: map[string]string{"category": "software-dev"}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	if r := c.(*Remotive); r.Name() != "remotive" || r.Category != "software-dev" {
		t.Errorf("got %+v", r)
	}
}

func TestRemotiveFetch(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/api/remote-jobs": "remotive/jobs.json"})
	r := &Remotive{Client: testClient(), BaseURL: srv.URL, Category: "software dev"}
	jobs, err := r.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := seen(); len(got) != 1 || got[0] != "/api/remote-jobs?category=software+dev" {
		t.Errorf("requests = %v", got)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d", len(jobs))
	}
	tests := []struct {
		name  string
		want  map[string]any
		tags  []string
		extra map[string]string
		at    time.Time
	}{
		{
			name: "full",
			want: map[string]any{
				"Source": "remotive", "ExternalID": "1934567", "Company": "Delta Data", "CompanySlug": "delta-data",
				"Title": "Senior Go Engineer", "URL": "https://remotive.com/remote-jobs/software-dev/senior-go-engineer-1934567",
				"Location": "Americas", "Remote": true, "SalaryText": "$80k - $110k",
				"Description": "Join our data team.\nRemote within UTC-3 ± 3h.",
			},
			tags:  []string{"golang", "aws", "kubernetes"},
			extra: map[string]string{"job_type": "full_time", "category": "Software Development"},
			at:    time.Date(2024, 11, 28, 14, 21, 5, 0, time.UTC),
		},
		{
			name: "sparse",
			want: map[string]any{"ExternalID": "1934568", "Title": "SRE", "Location": "Worldwide", "SalaryText": "", "Description": ""},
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

func TestRemotiveErrors(t *testing.T) {
	r := &Remotive{Client: testClient(), BaseURL: boardStatusServer(t, 404, "").URL}
	if _, err := r.Fetch(context.Background()); !IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	r.BaseURL = boardStatusServer(t, 200, "[").URL
	if _, err := r.Fetch(context.Background()); err == nil {
		t.Error("bad json should fail")
	}
}
