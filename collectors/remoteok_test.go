package collectors

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewRemoteOK(t *testing.T) {
	if _, err := NewRemoteOK(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	c, err := NewRemoteOK(profile.Source{}, testClient())
	if err != nil || c.Name() != "remoteok" || c.(*RemoteOK).BaseURL != "https://remoteok.com" {
		t.Fatalf("c=%v err=%v", c, err)
	}
}

func TestRemoteOKFetch(t *testing.T) {
	srv, _ := boardServer(t, map[string]string{"/api": "remoteok/api.json"})
	r := &RemoteOK{Client: testClient(), BaseURL: srv.URL}
	jobs, err := r.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d, want 2 (legal notice and malformed entry skipped)", len(jobs))
	}
	tests := []struct {
		name  string
		want  map[string]any
		tags  []string
		extra map[string]string
		at    time.Time
	}{
		{
			name: "with salary",
			want: map[string]any{
				"Source": "remoteok", "ExternalID": "1092345", "Company": "Zeta Systems", "CompanySlug": "zeta-systems",
				"Title": "Senior Golang Engineer", "URL": "https://remoteOK.com/remote-jobs/remote-senior-golang-engineer-zeta-1092345",
				"Location": "LATAM", "Remote": true, "SalaryMin": 70000.0, "SalaryMax": 100000.0, "SalaryCurr": "USD", "SalaryPeriod": "year",
				"Description": "Zeta builds observability tools.\n\nApply now!",
			},
			tags: []string{"golang", "backend", "senior"},
			extra: map[string]string{
				"attribution": "Remote OK", "slug": "remote-senior-golang-engineer-zeta-1092345",
				"apply_url": "https://remoteok.com/remote-jobs/remote-senior-golang-engineer-zeta-1092345/apply",
			},
			at: time.Date(2024, 11, 30, 10, 0, 0, 0, time.UTC),
		},
		{
			name:  "numeric id, no salary",
			want:  map[string]any{"ExternalID": "1092346", "SalaryMin": 0.0, "SalaryCurr": "", "Location": ""},
			extra: map[string]string{"attribution": "Remote OK", "slug": "remote-react-developer-eta-1092346"},
			at:    time.Date(2024, 11, 29, 10, 0, 0, 0, time.UTC),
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

func TestRemoteOKErrors(t *testing.T) {
	r := &RemoteOK{Client: testClient(), BaseURL: boardStatusServer(t, 403, "").URL}
	if _, err := r.Fetch(context.Background()); err == nil {
		t.Error("403 should fail")
	}
	r.BaseURL = boardStatusServer(t, 200, `{"legal":"x"}`).URL
	if _, err := r.Fetch(context.Background()); err == nil {
		t.Error("object should fail")
	}
}
