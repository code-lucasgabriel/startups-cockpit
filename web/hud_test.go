package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

func TestHUDLampsOnEveryPage(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/", jobPath(idPlatform), "/tracks", "/pipeline", "/close", "/health"} {
		body := e.mustGet(p)
		mustContain(t, body, `<ul class="hud"`, "FONTES", "FOLLOW-UP", "REVISÕES", "SEQUÊNCIA", "EM PROCESSO", "02/12 12:00")
	}
}

func TestHUDSourceAlertAndCounts(t *testing.T) {
	e := newEnv(t)
	// One healthy source and one that failed: the sources lamp goes red.
	for _, r := range []struct {
		src   string
		found int
		err   error
	}{{"greenhouse", 10, nil}, {"lever", 0, errors.New("404")}} {
		id, err := e.st.StartRun(r.src, testNow.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if err := e.st.FinishRun(id, testNow.Add(-time.Hour+time.Minute), r.found, r.err); err != nil {
			t.Fatal(err)
		}
	}
	// An application waiting 10 days lights the follow-up lamp.
	app := model.Application{JobID: idPlatform, State: model.StateApplied, History: []model.Transition{
		{From: model.StateSaved, To: model.StateApplied, At: testNow.Add(-10 * 24 * time.Hour)},
	}}
	if err := e.st.SaveApplication(app, testNow.Add(-10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	body := e.mustGet("/")
	mustContain(t, body,
		`class="lamp alert" href="/health"`, `<span class="num">1/2</span>`,
		`class="lamp caution" href="/pipeline"`,
		`class="lamp info" href="/pipeline"`,
	)
}

func TestHUDStaysDarkWhenStoreFails(t *testing.T) {
	e := newEnv(t)
	e.st.Close()
	h := (&server{d: Deps{Store: e.st, Now: func() time.Time { return testNow }}}).hud()
	if h.OK || h.Clock != "02/12 12:00" {
		t.Errorf("hud = %+v, want dark strip with clock", h)
	}
}

var gaugeRE = regexp.MustCompile(`aria-label="([A-ZÃÊÇ0-9 ]+): (\d+) de 100"`)

func TestFeedCluster(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/")
	mustContain(t, body, `class="panel cluster"`, "vagas no feed", "novas em 24h", "aplicar agora", "verificar local")
	got := map[string]string{}
	for _, m := range gaugeRE.FindAllStringSubmatch(body, -1) {
		got[m[1]] = m[2]
	}
	for _, k := range []string{"MELHOR FIT", "FIT TOP 10", "PRONTIDÃO"} {
		if _, ok := got[k]; !ok {
			t.Errorf("gauge %q missing; got %v", k, got)
		}
	}
	// The best fit dial matches the highest fit in the feed rows.
	items, err := e.st.Feed(store.FeedFilter{Limit: feedLimit})
	if err != nil {
		t.Fatal(err)
	}
	best := 0
	for _, it := range items {
		best = max(best, it.Score.Fit)
	}
	if best == 0 || got["MELHOR FIT"] != strconv.Itoa(best) {
		t.Errorf("MELHOR FIT = %s, want %d", got["MELHOR FIT"], best)
	}
}

func TestClusterMath(t *testing.T) {
	s := &server{d: Deps{Now: func() time.Time { return testNow }}}
	if c := s.cluster(nil); c != (cluster{}) {
		t.Errorf("empty cluster = %+v", c)
	}
	rows := []feedRow{
		{Fit: 90, Readiness: 70, Decision: "apply_now", Job: model.Job{BrazilEligible: model.EligibleYes, FirstSeen: testNow.Add(-time.Hour)}},
		{Fit: 61, Readiness: 20, Decision: "ignore", Job: model.Job{BrazilEligible: model.EligibleUnknown, FirstSeen: testNow.Add(-48 * time.Hour)}},
	}
	c := s.cluster(rows)
	want := cluster{Count: 2, BestFit: 90, TopFit: 76, Readiness: 45, ApplyNow: 1, Verify: 1, VerifyPct: 50, New24h: 1}
	if c != want {
		t.Errorf("cluster = %+v\nwant      %+v", c, want)
	}
}

func TestGaugeHelpers(t *testing.T) {
	for v, want := range map[int]string{0: "lo", 39: "lo", 40: "mid", 69: "mid", 70: "hi", 100: "hi"} {
		if got := level(v); got != want {
			t.Errorf("level(%d) = %s, want %s", v, got, want)
		}
	}
	if g := gauge(140, "X", "", ""); g.Value != 100 {
		t.Errorf("gauge clamps high: %+v", g)
	}
	if g := gauge(-5, "X", "", ""); g.Value != 0 {
		t.Errorf("gauge clamps low: %+v", g)
	}
	if dash(55) != "55 100" || dash(120) != "100 100" {
		t.Errorf("dash = %q %q", dash(55), dash(120))
	}
}

// A source switched off in config.yaml keeps its history on /health but no
// longer lights the sources alarm.
func TestDisabledSourceDoesNotAlarm(t *testing.T) {
	e := newEnv(t)
	for _, r := range []struct {
		src   string
		found int
		err   error
	}{{"greenhouse", 10, nil}, {"lever", 0, errors.New("lever plaid: status 404")}} {
		id, err := e.st.StartRun(r.src, testNow.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if err := e.st.FinishRun(id, testNow.Add(-time.Hour+time.Minute), r.found, r.err); err != nil {
			t.Fatal(err)
		}
	}
	cfg := e.cfg
	cfg.Sources = []profile.Source{{Name: "greenhouse", Enabled: true}, {Name: "lever", Enabled: false}}
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: cfg, Tracks: e.trk, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	body := get("/health")
	mustContain(t, body, `<tr class="disabled">`, ">desligada<", "lever plaid: status 404")
	mustNotContain(t, body, `<span class="badge bad">erro</span>`)
	mustContain(t, get("/"), `class="lamp on" href="/health"`, `<span class="num">1/1</span>`)
}
