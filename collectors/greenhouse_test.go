package collectors

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGreenhouseFetchMapsJobsAndSurvivesDeadSlug(t *testing.T) {
	srv := newATSFake(t, map[string]string{
		"/v1/boards/acme/jobs":   "testdata/greenhouse/acme_jobs.json",
		"/v1/boards/acme":        "testdata/greenhouse/acme_board.json",
		"/v1/boards/globex/jobs": "testdata/greenhouse/globex_jobs.json",
	})
	g := &Greenhouse{Client: testClient(), BaseURL: srv.URL + "/", Slugs: []string{"acme", "dead", "globex"}}
	jobs, err := g.Fetch(context.Background())

	var se *SlugError
	if !errors.As(err, &se) || se.Slug != "dead" || se.Source != "greenhouse" || !IsNotFound(err) {
		t.Fatalf("err = %v, want 404 SlugError for dead", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3", len(jobs))
	}
	if !slices.Contains(srv.Hits(), "/v1/boards/acme/jobs?content=true") {
		t.Errorf("hits = %v, want content=true", srv.Hits())
	}

	j := jobs[0]
	if j.Source != "greenhouse" || j.ExternalID != "4012345006" || j.Company != "Acme Labs" || j.CompanySlug != "acme" {
		t.Errorf("identity = %+v", j)
	}
	if j.Title != "Senior Platform Engineer" || j.URL != "https://boards.greenhouse.io/acme/jobs/4012345006" {
		t.Errorf("title/url = %q %q", j.Title, j.URL)
	}
	if j.Location != "Remote - Americas" || !j.Remote {
		t.Errorf("location = %q remote=%v", j.Location, j.Remote)
	}
	for _, want := range []string{"About Acme", `"boring" infrastructure`, "What you'll do", "- Own our Kubernetes platform"} {
		if !strings.Contains(j.Description, want) {
			t.Errorf("description missing %q:\n%s", want, j.Description)
		}
	}
	if strings.ContainsAny(j.Description, "<>") || strings.Contains(j.Description, "&lt;") {
		t.Errorf("description still has HTML: %q", j.Description)
	}
	if want := time.Date(2026, 11, 2, 14, 15, 0, 0, time.UTC); !j.PostedAt.Equal(want) {
		t.Errorf("posted = %v, want first_published %v", j.PostedAt, want)
	}
	if j.Extra["departments"] != "Engineering" || j.Extra["offices"] != "Remote, New York" {
		t.Errorf("extra = %v", j.Extra)
	}

	pm := jobs[1]
	if pm.Remote || pm.Company != "Acme Labs" {
		t.Errorf("pm = %+v", pm)
	}
	if want := time.Date(2026, 11, 25, 18, 0, 0, 0, time.UTC); !pm.PostedAt.Equal(want) {
		t.Errorf("pm posted = %v, want updated_at %v", pm.PostedAt, want)
	}
	if _, ok := pm.Extra["departments"]; ok {
		t.Errorf("pm extra = %v", pm.Extra)
	}

	gx := jobs[2]
	if gx.Company != "Globex Corporation" || gx.CompanySlug != "globex" || !gx.Remote {
		t.Errorf("globex = %+v", gx)
	}
	if gx.Extra["departments"] != "Engineering, Payments" || gx.Extra["offices"] != "LATAM" {
		t.Errorf("globex extra = %v", gx.Extra)
	}
	if gx.Description != "Join Globex.\nContractor role, paid in USD." {
		t.Errorf("globex description = %q", gx.Description)
	}
	if slices.Contains(srv.Hits(), "/v1/boards/globex") {
		t.Error("board name fetched although jobs carry company_name")
	}
}

func TestGreenhouseCompanyNameFallbacks(t *testing.T) {
	srv := newATSFake(t, map[string]string{
		"/v1/boards/acme/jobs":    "testdata/greenhouse/acme_jobs.json",
		"/v1/boards/empty/jobs":   `{"jobs":[],"meta":{"total":0}}`,
		"/v1/boards/badname/jobs": `{"jobs":[{"id":1,"title":"X","location":{"name":"Remote"}}]}`,
		"/v1/boards/badname":      `{"name":"  "}`,
	})
	g := &Greenhouse{Client: testClient(), BaseURL: srv.URL, Slugs: []string{"acme", "empty", "badname"}}
	jobs, err := g.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 || jobs[0].Company != "acme" || jobs[2].Company != "badname" {
		t.Errorf("jobs = %+v", jobs)
	}
	if slices.Contains(srv.Hits(), "/v1/boards/empty") {
		t.Error("board name fetched for an empty board")
	}
}

func TestGreenhouseBadJSONAndDefaults(t *testing.T) {
	srv := newATSFake(t, map[string]string{"/v1/boards/acme/jobs": `<html>`})
	g := &Greenhouse{Client: testClient(), BaseURL: srv.URL, Slugs: []string{"acme"}}
	jobs, err := g.Fetch(context.Background())
	if len(jobs) != 0 || err == nil || !strings.Contains(err.Error(), "decode jobs") {
		t.Errorf("jobs=%v err=%v", jobs, err)
	}
	if (&Greenhouse{}).base() != GreenhouseBaseURL {
		t.Error("default base")
	}
	if !atsParseTime("", "garbage").IsZero() {
		t.Error("atsParseTime should be zero for garbage")
	}
}
