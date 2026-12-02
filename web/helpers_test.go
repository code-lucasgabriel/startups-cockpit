package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// brt is the user's location in tests: dates render in it.
var brt = time.FixedZone("BRT", -3*3600)

// testNow is the fixed clock of every test.
var testNow = time.Date(2026, 12, 2, 12, 0, 0, 0, brt)

const (
	idPlatform = "greenhouse:acme:1"
	idBackend  = "lever:globex:2"
	idUSOnly   = "ashby:initech:3"
	idEvil     = "remoteok:evil:4"
	idSlash    = "github:acme:acme/jobs#12"
	idUnscored = "hn:hooli:5"
)

type env struct {
	t     *testing.T
	st    *store.Store
	prof  *profile.Profile
	cfg   profile.Config
	trk   map[string]*tracks.Track
	h     http.Handler
	jobs  map[string]model.Job
	token string
}

func days(n int) time.Time { return testNow.AddDate(0, 0, -n) }

func seedJobs() []model.Job {
	return []model.Job{
		{
			ID: idPlatform, CompanyID: "acme", Company: "Acme", Title: "Platform Engineer",
			URL: "https://boards.greenhouse.io/acme/jobs/1", Location: "Remote - Brazil",
			Family: model.FamilyPlatform, Seniority: model.SeniorityJunior,
			BrazilEligible: model.EligibleYes, EligibilityEvidence: "Remote - Brazil",
			ContractType: model.ContractContractor, Currency: "USD",
			SalaryMinUSDYear: 60000, SalaryMaxUSDYear: 80000,
			SkillsRequired: []string{"go", "kubernetes", "terraform"},
			Tags:           []string{"international", "usd", "yc"},
			Description:    "We build infra.\nYou will run Kubernetes.",
			FirstSeen:      days(2), Source: "greenhouse",
		},
		{
			ID: idBackend, CompanyID: "globex", Company: "Globex", Title: "Backend Developer",
			URL: "https://jobs.lever.co/globex/2", Location: "Remote",
			Family: model.FamilyBackend, Seniority: model.SeniorityMid,
			BrazilEligible: model.EligibleUnknown,
			SkillsRequired: []string{"python", "kafka", "rust", "kubernetes"},
			FirstSeen:      days(10), Source: "lever",
		},
		{
			ID: idUSOnly, CompanyID: "initech", Company: "Initech", Title: "Infra Engineer",
			URL: "https://jobs.ashbyhq.com/initech/3", Location: "US only",
			Family: model.FamilyInfra, Seniority: model.SeniorityJunior,
			BrazilEligible: model.EligibleNo, EligibilityEvidence: "Must be located in the US",
			SalaryMinUSDYear: 90000, SalaryMaxUSDYear: 110000,
			SkillsRequired: []string{"go"},
			FirstSeen:      days(1), Source: "ashby",
		},
		{
			ID: idEvil, CompanyID: "evil", Company: "<b>Evil</b> Corp", Title: `<script>alert("title")</script> Engineer`,
			URL: "javascript:alert(1)", Family: model.FamilyData, Seniority: model.SeniorityJunior,
			BrazilEligible: model.EligibleUnknown,
			Description:    "Line one <script>alert(\"desc\")</script>\n<img src=x onerror=alert(1)>",
			FirstSeen:      days(3), Source: "remoteok",
		},
		{
			ID: idSlash, CompanyID: "acme", Company: "Acme", Title: "Go Contributor",
			URL: "https://github.com/acme/jobs/issues/12", Family: model.FamilyDevtools,
			BrazilEligible: model.EligibleYes, SkillsRequired: []string{"go"},
			FirstSeen: days(4), Source: "github",
		},
		{
			ID: idUnscored, CompanyID: "hooli", Company: "Hooli", Title: "Data Engineer",
			URL: "https://news.ycombinator.com/item?id=5", Family: model.FamilyData,
			BrazilEligible: model.EligibleYes, FirstSeen: days(0), Source: "hn",
		},
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	prof, err := profile.LoadProfile("../config/profile.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg := profile.DefaultConfig()
	trk, err := tracks.Load()
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, prof: prof, cfg: cfg, trk: trk, jobs: map[string]model.Job{}}
	jobs := seedJobs()
	if _, err := st.UpsertJobs(jobs, testNow); err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		e.jobs[j.ID] = j
		if j.ID == idUnscored {
			continue
		}
		if err := st.SaveScore(score.Evaluate(j, prof, cfg, nil, nil), testNow); err != nil {
			t.Fatal(err)
		}
	}
	e.h, err = New(Deps{Store: st, Profile: prof, Config: cfg, Tracks: trk, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	e.token = e.csrfToken()
	return e
}

var csrfRE = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// csrfToken reads the token from a page, as a browser would.
func (e *env) csrfToken() string {
	e.t.Helper()
	_, body := e.get(jobPath(idPlatform))
	m := csrfRE.FindStringSubmatch(body)
	if m == nil {
		e.t.Fatal("no csrf token on the job page")
	}
	return m[1]
}

func (e *env) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) get(path string) (int, string) {
	e.t.Helper()
	rec := e.do(httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

// mustGet fetches a page and fails unless it is a 200.
func (e *env) mustGet(path string) string {
	e.t.Helper()
	code, body := e.get(path)
	if code != http.StatusOK {
		e.t.Fatalf("GET %s = %d, want 200\n%s", path, code, body)
	}
	return body
}

// post sends a same-origin form with the token unless the form already
// sets one. Extra headers are applied after the defaults.
func (e *env) post(path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	if _, ok := form[csrfField]; !ok {
		form.Set(csrfField, e.token)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://"+req.Host)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return e.do(req)
}

func (e *env) app(id string) (model.Application, bool) {
	e.t.Helper()
	a, err := e.st.GetApplication(id)
	if err == store.ErrNotFound {
		return a, false
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return a, true
}

func (e *env) score(id string) model.Score {
	e.t.Helper()
	sc, _, err := e.st.GetScore(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return sc
}

func mustContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(body, s) {
			t.Errorf("body does not contain %q", s)
		}
	}
}

func mustNotContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(body, s) {
			t.Errorf("body contains %q", s)
		}
	}
}

var readinessRE = regexp.MustCompile(`<span class="big">(\d+)</span><span>prontidão</span>`)

func readinessOn(t *testing.T, body string) string {
	t.Helper()
	m := readinessRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no readiness on the job page")
	}
	return m[1]
}
