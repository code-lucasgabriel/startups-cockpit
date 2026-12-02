package collectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// boardFixture reads collectors/testdata/<path>.
func boardFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", path))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// boardServer serves fixtures by request path (with query when the key has
// a "?"). Unknown routes get 404. It records every request URI.
func boardServer(t *testing.T, routes map[string]string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.RequestURI())
		mu.Unlock()
		file, ok := routes[r.URL.RequestURI()]
		if !ok {
			file, ok = routes[r.URL.Path]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(boardFixture(t, file))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

func boardStatusServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestNewHimalayas(t *testing.T) {
	if _, err := NewHimalayas(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	c, err := NewHimalayas(profile.Source{Params: map[string]string{"country": "AR", "max_pages": "2"}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	h := c.(*Himalayas)
	if h.Name() != "himalayas" || h.Country != "AR" || h.MaxPages != 2 || h.BaseURL != "https://himalayas.app" {
		t.Errorf("got %+v", h)
	}
	c, _ = NewHimalayas(profile.Source{Params: map[string]string{"max_pages": "x"}}, testClient())
	if h := c.(*Himalayas); h.Country != "BR" || h.MaxPages != 5 {
		t.Errorf("defaults: %+v", h)
	}
}

func TestHimalayasFetchPaginates(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{
		"/jobs/api/search?country=BR":        "himalayas/page1.json",
		"/jobs/api/search?country=BR&page=2": "himalayas/page2.json",
	})
	c, _ := NewHimalayas(profile.Source{}, testClient())
	h := c.(*Himalayas)
	h.BaseURL = srv.URL
	jobs, err := h.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 || len(seen()) != 2 {
		t.Fatalf("jobs=%d requests=%v", len(jobs), seen())
	}

	j := jobs[0]
	want := map[string]any{
		"Source": "himalayas", "ExternalID": "https://himalayas.app/companies/acme-pay/jobs/senior-backend-engineer-go",
		"Company": "Acme Pay", "CompanySlug": "acme-pay", "Title": "Senior Backend Engineer (Go)",
		"URL": "https://boards.greenhouse.io/acmepay/jobs/123", "Location": "Brazil, Argentina",
		"Remote": true, "SalaryMin": 90000.0, "SalaryMax": 120000.0, "SalaryCurr": "USD", "SalaryPeriod": "year",
	}
	boardCheck(t, j, want)
	if j.Description != "We are hiring a Go engineer.\n\n- Kubernetes\n- Postgres" {
		t.Errorf("description = %q", j.Description)
	}
	if !j.PostedAt.Equal(time.Unix(1733011200, 0)) {
		t.Errorf("posted = %v", j.PostedAt)
	}
	if !reflect.DeepEqual(j.Tags, []string{"backend", "golang"}) {
		t.Errorf("tags = %v", j.Tags)
	}
	if j.Extra["timezones"] != "-3, -5" || j.Extra["seniority"] != "Senior" || j.Extra["employment_type"] != "Full Time" || j.Extra["listing_url"] != "https://himalayas.app/companies/acme-pay/jobs/senior-backend-engineer-go" {
		t.Errorf("extra = %v", j.Extra)
	}

	j = jobs[1]
	boardCheck(t, j, map[string]any{
		"CompanySlug": "beta-labs", "URL": "https://himalayas.app/companies/beta-labs/jobs/frontend-developer",
		"Location": "Brazil", "SalaryCurr": "", "SalaryPeriod": "", "Description": "React & TypeScript",
	})
	if !j.PostedAt.IsZero() || j.Tags != nil {
		t.Errorf("posted=%v tags=%v", j.PostedAt, j.Tags)
	}
	if _, ok := j.Extra["listing_url"]; ok {
		t.Errorf("listing_url should be absent when guid is the link: %v", j.Extra)
	}

	j = jobs[2]
	boardCheck(t, j, map[string]any{"Location": "Worldwide", "SalaryMin": 60000.0, "SalaryCurr": "EUR"})
	if j.Extra["seniority"] != "Mid-level, Senior" {
		t.Errorf("extra = %v", j.Extra)
	}
}

func TestHimalayasStopsAtMaxPages(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/jobs/api/search": "himalayas/page1.json"})
	h := &Himalayas{Client: testClient(), BaseURL: srv.URL, Country: "BR", MaxPages: 1}
	jobs, err := h.Fetch(context.Background())
	if err != nil || len(jobs) != 2 || len(seen()) != 1 {
		t.Fatalf("jobs=%d err=%v requests=%v", len(jobs), err, seen())
	}
}

func TestHimalayasEmptyExtraAndErrors(t *testing.T) {
	j := (&Himalayas{}).mapJob(himalayasJob{Title: "X", ApplicationLink: "https://x"})
	if j.Extra != nil || j.ExternalID != "https://x" {
		t.Errorf("got %+v", j)
	}
	h := &Himalayas{Client: testClient(), BaseURL: boardStatusServer(t, 404, "").URL}
	if _, err := h.Fetch(context.Background()); !IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	h.BaseURL = boardStatusServer(t, 200, "{not json").URL
	if _, err := h.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("err = %v", err)
	}
}

func TestBoardStrings(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{`"Brazil"`, []string{"Brazil"}},
		{`""`, nil},
		{`["a","",3,{"name":"Chile"},{"alpha2":"BR"},{"x":1},true]`, []string{"a", "3", "Chile", "BR", "true"}},
		{`[]`, []string{}},
	}
	for _, tt := range tests {
		var b boardStrings
		if err := json.Unmarshal([]byte(tt.in), &b); err != nil {
			t.Fatalf("%s: %v", tt.in, err)
		}
		if len(b) != len(tt.want) || (len(b) > 0 && !reflect.DeepEqual([]string(b), tt.want)) {
			t.Errorf("%s = %#v, want %#v", tt.in, b, tt.want)
		}
	}
	var b boardStrings
	if err := json.Unmarshal([]byte(`{"a":1}`), &b); err == nil {
		t.Error("object should fail")
	}
}

func TestBoardID(t *testing.T) {
	for in, want := range map[string]string{`"123"`: "123", `456`: "456", `7.5`: "7.5"} {
		var id boardID
		if err := json.Unmarshal([]byte(in), &id); err != nil || string(id) != want {
			t.Errorf("%s = %q, %v", in, id, err)
		}
	}
	var id boardID
	if err := json.Unmarshal([]byte(`[1]`), &id); err == nil {
		t.Error("array should fail")
	}
}

func TestBoardHelpers(t *testing.T) {
	if got := boardSlug("  Acme Pay, Inc. (BR) "); got != "acme-pay-inc-br" {
		t.Errorf("slug = %q", got)
	}
	if got := boardSlug("São Paulo Tech"); got != "são-paulo-tech" {
		t.Errorf("slug = %q", got)
	}
	times := map[string]time.Time{
		"2024-01-15T10:00:00":             time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		"2024-01-15T10:00:00+00:00":       time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		"2024-01-15T10:00:00.000Z":        time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		"Mon, 15 Jan 2024 10:00:00 +0000": time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		"2024-01-15":                      time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC),
		"yesterday":                       {},
	}
	for in, want := range times {
		if got := boardParseTime(in); !got.Equal(want) {
			t.Errorf("parse %q = %v", in, got)
		}
	}
	if got := boardLowerAll([]string{" Go ", "go", "", "K8s"}); !reflect.DeepEqual(got, []string{"go", "k8s"}) {
		t.Errorf("lower = %v", got)
	}
	if boardParamInt(map[string]string{"n": "-1"}, "n", 4) != 4 || boardParamInt(map[string]string{"n": " 7 "}, "n", 4) != 7 {
		t.Error("param int")
	}
}

// boardCheck compares named RawJob fields.
func boardCheck(t *testing.T, j any, want map[string]any) {
	t.Helper()
	v := reflect.ValueOf(j)
	for name, w := range want {
		f := v.FieldByName(name)
		if !f.IsValid() {
			t.Fatalf("no field %s", name)
		}
		if got := f.Interface(); !reflect.DeepEqual(got, w) {
			t.Errorf("%s = %#v, want %#v", name, got, w)
		}
	}
}

// The live API once ignored the paging parameter and returned page 1 again;
// the collector must stop instead of counting the same jobs five times.
func TestHimalayasStopsWhenPageRepeats(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{
		"/jobs/api/search?country=BR":        "himalayas/page1.json",
		"/jobs/api/search?country=BR&page=2": "himalayas/page1.json",
		"/jobs/api/search?country=BR&page=3": "himalayas/page2.json",
	})
	c, _ := NewHimalayas(profile.Source{}, testClient())
	h := c.(*Himalayas)
	h.BaseURL = srv.URL
	jobs, err := h.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, j := range jobs {
		if ids[j.ExternalID] {
			t.Errorf("duplicate job %s", j.ExternalID)
		}
		ids[j.ExternalID] = true
	}
	if len(seen()) != 2 {
		t.Errorf("requests = %v, want stop after the repeated page", seen())
	}
}

// Himalayas sends the pay period in salaryPeriod (annual, monthly, hourly)
// and may send a null currency. The collector used to label every amount as
// yearly, so a 22,000-26,000 USD monthly contract became a 26k yearly pay.
func TestHimalayasSalaryPeriodAndCurrency(t *testing.T) {
	srv, _ := boardServer(t, map[string]string{"/jobs/api/search": "himalayas/periods.json"})
	h := &Himalayas{Client: testClient(), BaseURL: srv.URL, Country: "BR", MaxPages: 1}
	jobs, err := h.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ title, curr, period string }{
		{"Oncologist", "USD", "hour"},
		{"Fan Chat Specialist — Creator Subscription Platforms (18+)", "USD", "month"},
		{"Estágio em Recrutamento e Seleção", "BRL", "month"},
		{"Staff Software Engineer", "USD", "month"},
		{"Backend Engineer", "", "year"}, // null currency: normalize reads it from the text
	}
	if len(jobs) != len(want) {
		t.Fatalf("jobs = %d, want %d", len(jobs), len(want))
	}
	for i, w := range want {
		boardCheck(t, jobs[i], map[string]any{"Title": w.title, "SalaryCurr": w.curr, "SalaryPeriod": w.period})
	}

	n := normalize.New(dictionaries.MustLoad(), profile.DefaultConfig())
	staff := n.Normalize(jobs[3], nil, time.Now())
	if staff.SalaryMinUSDYear != 264000 || staff.SalaryMaxUSDYear != 312000 {
		t.Errorf("monthly USD pay = %d-%d a year, want 264000-312000", staff.SalaryMinUSDYear, staff.SalaryMaxUSDYear)
	}
	eur := n.Normalize(jobs[4], nil, time.Now())
	if eur.Currency != "EUR" {
		t.Errorf("currency = %q, want EUR read from the description", eur.Currency)
	}
}

func TestHimalayasPeriod(t *testing.T) {
	for in, want := range map[string]string{
		"annual": "year", "Yearly": "year", "monthly": "month", "HOURLY": "hour",
		"weekly": "", "daily": "", "": "",
	} {
		if got := himalayasPeriod(in); got != want {
			t.Errorf("himalayasPeriod(%q) = %q, want %q", in, got, want)
		}
	}
}
