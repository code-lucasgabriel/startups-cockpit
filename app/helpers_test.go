package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// clock is a settable fake clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func exampleProfile(t *testing.T) *profile.Profile {
	t.Helper()
	p, err := profile.LoadProfile("../config/profile.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// newTestApp returns an App on a temp database with a fake clock and a
// client that never waits or retries.
func newTestApp(t *testing.T, cfg profile.Config) (*App, *clock) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a, err := New(st, exampleProfile(t), cfg)
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: t0}
	a.Now = clk.Now
	a.StatePath = filepath.Join(dir, "cockpit.db.state.json")
	a.Client = testClient()
	return a, clk
}

// localOnly refuses every request that is not to the loopback address, so
// a test can never reach the real network.
type localOnly struct{ next http.RoundTripper }

func (l localOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if h := r.URL.Hostname(); h != "127.0.0.1" && h != "::1" && h != "localhost" {
		return nil, fmt.Errorf("test: network access to %s refused", h)
	}
	return l.next.RoundTrip(r)
}

func testClient() *collectors.Client {
	c := collectors.NewClient("cockpit-test")
	c.HTTP = &http.Client{Transport: localOnly{http.DefaultTransport}, Timeout: 10 * time.Second}
	c.MinGap = 0
	c.HostGap = nil
	c.MaxRetries = 0
	c.Backoff = time.Millisecond
	return c
}

// fakeSources serves Greenhouse, Ashby, Lever, HN, Himalayas and the YC
// directory from one httptest server. Responses depend on round, so a test
// can make jobs disappear between collections.
type fakeSources struct {
	mu    sync.Mutex
	round int
	hits  map[string]int
	srv   *httptest.Server
}

type ghJobFx struct {
	ID          int64            `json:"id"`
	Title       string           `json:"title"`
	AbsoluteURL string           `json:"absolute_url"`
	CompanyName string           `json:"company_name"`
	Location    map[string]any   `json:"location"`
	Content     string           `json:"content"`
	Departments []map[string]any `json:"departments"`
}

func ghJob(id int64, company, title, loc, content string) ghJobFx {
	return ghJobFx{
		ID: id, Title: title, CompanyName: company,
		AbsoluteURL: "https://boards.greenhouse.io/x/jobs/" + itoa(id),
		Location:    map[string]any{"name": loc},
		Content:     content,
	}
}

func itoa(i int64) string { b, _ := json.Marshal(i); return string(b) }

func (f *fakeSources) Round() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.round
}

func (f *fakeSources) SetRound(r int) {
	f.mu.Lock()
	f.round = r
	f.mu.Unlock()
}

func (f *fakeSources) Hits(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for k, v := range f.hits {
		if strings.HasPrefix(k, prefix) {
			n += v
		}
	}
	return n
}

const (
	descPlatform = `<p>Acme Cloud (YC W24) is a seed-stage startup.</p>
<h3>What you'll need</h3><ul><li>Go in production</li><li>Kubernetes, PostgreSQL</li><li>Terraform</li></ul>
<h3>Nice to have</h3><ul><li>Kafka</li></ul>
<p>Contractor role paid in USD through Deel. Salary: $70,000 - $100,000 per year.</p>`
	descBackendUS = `<p>Backend engineer working with Go and PostgreSQL. You must be located in the US.</p>`
	descData      = `<p>Data engineer working with Python and Kafka on our streaming platform.</p>`
	descNew       = `<p>Site reliability engineer: Go, Kubernetes, Terraform. Contractor, paid in USD.</p>`
	descDelta     = `<p>Infrastructure engineer: Go, Kubernetes and AWS. We hire in LATAM.</p>`
)

func newFakeSources(t *testing.T) *fakeSources {
	t.Helper()
	f := &fakeSources{hits: map[string]int{}}
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	// Greenhouse: board acmecloud (job 3 disappears in round 1, job 4
	// appears) and board delta (only reachable once YC + detection found it).
	mux.HandleFunc("GET /gh/v1/boards/{token}/jobs", func(w http.ResponseWriter, r *http.Request) {
		round := f.Round()
		switch r.PathValue("token") {
		case "acmecloud":
			jobs := []ghJobFx{
				ghJob(1, "Acme Cloud", "Platform Engineer", "Remote - LATAM", descPlatform),
				ghJob(2, "Acme Cloud", "Backend Engineer", "Remote (US only)", descBackendUS),
			}
			if round == 0 {
				jobs = append(jobs, ghJob(3, "Acme Cloud", "Data Engineer", "Remote", descData))
			} else {
				jobs = append(jobs, ghJob(4, "Acme Cloud", "Site Reliability Engineer", "Remote - Americas", descNew))
			}
			write(w, map[string]any{"jobs": jobs})
		case "delta":
			write(w, map[string]any{"jobs": []ghJobFx{ghJob(10, "Delta", "Infrastructure Engineer", "Remote", descDelta)}})
		default:
			http.NotFound(w, r)
		}
	})
	// Ashby: betaworks drops one job in round 1, deadboard is always 404,
	// so the run is partial and nothing may be marked gone.
	mux.HandleFunc("GET /ashby/posting-api/job-board/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") != "betaworks" {
			http.NotFound(w, r)
			return
		}
		jobs := []map[string]any{{
			"id": "b1", "title": "Frontend Engineer", "location": "Brazil", "isRemote": true,
			"jobUrl": "https://jobs.ashbyhq.com/betaworks/b1", "descriptionPlain": "React and TypeScript. Remote from Brazil.",
		}}
		if f.Round() == 0 {
			jobs = append(jobs, map[string]any{
				"id": "b2", "title": "Mobile Engineer", "location": "Brazil", "isRemote": true,
				"jobUrl": "https://jobs.ashbyhq.com/betaworks/b2", "descriptionPlain": "Kotlin and Swift.",
			})
		}
		write(w, map[string]any{"jobs": jobs})
	})
	// Lever is down.
	mux.HandleFunc("/lever/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	// Himalayas answers but has nothing: a health alert, not a failure.
	mux.HandleFunc("GET /him/jobs/api/search", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"offset": 0, "limit": 20, "totalCount": 0, "jobs": []any{}})
	})
	// HN thread with one parsable comment and one that is not a header.
	mux.HandleFunc("GET /hn/api/v1/items/{id}", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{
			"id": 777, "title": "Ask HN: Who is hiring? (December 2026)",
			"children": []map[string]any{
				{"id": 1001, "author": "gamma", "created_at_i": t0.Unix(),
					"text": "Gamma | DevOps Engineer | Remote (Worldwide) | $120k-$150k<p>We run Go and Kubernetes. Contractors welcome."},
				{"id": 1002, "author": "x", "created_at_i": t0.Unix(), "text": "Just a comment without a header."},
			},
		})
	})
	// YC directory: Delta is hiring and has no known ATS yet.
	mux.HandleFunc("GET /yc/api/companies/all.json", func(w http.ResponseWriter, r *http.Request) {
		write(w, []map[string]any{
			{"name": "Delta", "slug": "delta", "website": "https://delta.dev", "batch": "Winter 2025",
				"stage": "Early", "industries": []string{"Infrastructure"}, "isHiring": true},
			{"name": "Sleepy", "slug": "sleepy", "website": "https://sleepy.io", "isHiring": false},
		})
	})
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits[r.URL.Path]++
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// config returns a config with every fake source enabled.
func (f *fakeSources) config() profile.Config {
	cfg := profile.DefaultConfig()
	u := f.srv.URL
	cfg.Sources = []profile.Source{
		{Name: "greenhouse", Enabled: true, Every: "6h", Slugs: []string{"acmecloud"}, Params: map[string]string{"base_url": u + "/gh"}},
		{Name: "ashby", Enabled: true, Every: "6h", Slugs: []string{"betaworks", "deadboard"}, Params: map[string]string{"base_url": u + "/ashby"}},
		{Name: "lever", Enabled: true, Every: "6h", Slugs: []string{"broken"}, Params: map[string]string{"base_url": u + "/lever"}},
		{Name: "hn", Enabled: true, Every: "720h", Params: map[string]string{"base_url": u + "/hn", "story_id": "777"}},
		{Name: "himalayas", Enabled: true, Every: "24h", Params: map[string]string{"base_url": u + "/him", "max_pages": "1"}},
		{Name: "yc", Enabled: true, Every: "24h", Params: map[string]string{"base_url": u + "/yc", "detect_limit": "5"}},
		{Name: "remotive", Enabled: false, Params: map[string]string{"base_url": u + "/remotive"}},
	}
	return cfg
}
