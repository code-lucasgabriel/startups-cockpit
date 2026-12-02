package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

func reportOf(t *testing.T, rep CollectReport, source string) SourceReport {
	t.Helper()
	for _, s := range rep.Sources {
		if s.Source == source {
			return s
		}
	}
	t.Fatalf("no report for %s in %+v", source, rep.Sources)
	return SourceReport{}
}

func feedIDs(t *testing.T, a *App) []string {
	t.Helper()
	items, err := a.Store.Feed(store.FeedFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i, it := range items {
		if i > 0 && it.Score.Fit > items[i-1].Score.Fit {
			t.Errorf("feed not ordered by fit at %d: %d > %d", i, it.Score.Fit, items[i-1].Score.Fit)
		}
		ids = append(ids, it.Job.ID)
	}
	return ids
}

func alertSources(d Digest) []string {
	var out []string
	for _, a := range d.Alerts {
		out = append(out, a.Source)
	}
	return out
}

// TestEndToEnd runs collect → normalize → store → rescore → feed → digest
// twice against fake sources, the second time after jobs changed.
func TestEndToEnd(t *testing.T) {
	ctx := context.Background()
	f := newFakeSources(t)
	a, clk := newTestApp(t, f.config())

	// ---- Round 0 ----
	rep, err := a.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.Sources[0].Source; got != "yc" {
		t.Errorf("discoverers must run first, got %s", got)
	}
	yc := reportOf(t, rep, "yc")
	if yc.Err != nil || yc.Companies != 1 || yc.Detected != 1 {
		t.Errorf("yc = %+v", yc)
	}
	gh := reportOf(t, rep, "greenhouse")
	if gh.Err != nil || gh.Found != 4 || gh.New != 4 {
		t.Errorf("greenhouse = %+v (want acmecloud's 3 jobs + delta's 1 from the registry)", gh)
	}
	ash := reportOf(t, rep, "ashby")
	var slugErr interface{ Unwrap() error }
	if ash.Err == nil || !errors.As(ash.Err, &slugErr) || ash.New != 2 {
		t.Errorf("ashby = %+v, want 2 jobs saved despite the dead board", ash)
	}
	if lv := reportOf(t, rep, "lever"); lv.Err == nil || lv.Found != 0 {
		t.Errorf("lever = %+v, want an error", lv)
	}
	// Sources after the failing one still ran.
	if hn := reportOf(t, rep, "hn"); hn.Err != nil || hn.New != 1 {
		t.Errorf("hn = %+v", hn)
	}
	if him := reportOf(t, rep, "himalayas"); him.Err != nil || him.Found != 0 {
		t.Errorf("himalayas = %+v", him)
	}
	if f.Hits("/remotive") != 0 || slices.ContainsFunc(rep.Sources, func(s SourceReport) bool { return s.Source == "remotive" }) {
		t.Error("disabled source ran")
	}
	if rep.Rescored != 7 || rep.NewJobs() != 7 || len(rep.Failed()) != 2 {
		t.Errorf("rescored=%d new=%d failed=%d", rep.Rescored, rep.NewJobs(), len(rep.Failed()))
	}

	// Registry: Delta discovered and detected on Greenhouse; Sleepy is not hiring.
	delta, err := a.Store.GetCompany("delta")
	if err != nil || delta.ATS != "greenhouse" || delta.ATSSlug != "delta" {
		t.Errorf("delta = %+v, %v", delta, err)
	}
	if _, err := a.Store.GetCompany("sleepy"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("sleepy should not be stored: %v", err)
	}
	// The Delta job carries the registry tags (looked up by ATS slug).
	dj, err := a.Store.GetJob("greenhouse:delta:10")
	if err != nil || !slices.Contains(dj.Tags, "yc") || !slices.Contains(dj.Tags, "early-stage") {
		t.Errorf("delta job tags = %v, %v", dj.Tags, err)
	}

	// Eligibility and hard filters.
	wantElig := map[string]model.Eligibility{
		"greenhouse:acmecloud:1": model.EligibleYes,
		"greenhouse:acmecloud:2": model.EligibleNo,
		"greenhouse:acmecloud:3": model.EligibleUnknown,
		"ashby:betaworks:b1":     model.EligibleYes,
		"hn:gamma:1001":          model.EligibleYes,
	}
	for id, want := range wantElig {
		j, err := a.Store.GetJob(id)
		if err != nil || j.BrazilEligible != want {
			t.Errorf("%s eligibility = %q (%v), want %q", id, j.BrazilEligible, err, want)
		}
	}
	usOnly, _, err := a.Store.GetScore("greenhouse:acmecloud:2")
	if err != nil || usOnly.Passed() || usOnly.Decision != "ignore" {
		t.Errorf("US-only score = %+v, %v", usOnly, err)
	}
	unknown, _, _ := a.Store.GetScore("greenhouse:acmecloud:3")
	if !unknown.VerifyLocation || !unknown.Passed() {
		t.Errorf("unknown eligibility must pass with the verify badge: %+v", unknown)
	}

	// Feed: eligible and unknown jobs by fit, the US-only job left out.
	want := []string{
		"hn:gamma:1001",
		"greenhouse:acmecloud:1",
		"greenhouse:delta:10",
		"greenhouse:acmecloud:3",
		"ashby:betaworks:b1",
		"ashby:betaworks:b2",
	}
	if got := feedIDs(t, a); !slices.Equal(got, want) {
		t.Errorf("feed = %v\nwant   %v", got, want)
	}

	// FX fixed for the collection day.
	rates, day, err := a.Store.FXOn(clk.Now())
	if err != nil || !sameUTCDay(day, clk.Now()) || rates["BRL"] != 5.0 {
		t.Errorf("fx = %v on %v, %v", rates, day, err)
	}

	// Digest: no digest sent yet, so the last 24h.
	d, err := a.Digest(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Since.Equal(clk.Now().Add(-24*time.Hour)) || d.TotalJobs != 6 || len(d.Jobs) != 6 {
		t.Fatalf("digest since=%v total=%d jobs=%d", d.Since, d.TotalJobs, len(d.Jobs))
	}
	top := d.Jobs[0]
	if top.JobID != "hn:gamma:1001" || top.Fit < d.Jobs[1].Fit || top.DecisionLabel == "" || top.BiggestGapName == "" || top.Summary == "" {
		t.Errorf("top = %+v", top)
	}
	if !d.Jobs[3].VerifyLocation {
		t.Errorf("job %s should carry the verify badge", d.Jobs[3].JobID)
	}
	if got := alertSources(d); !slices.Equal(got, []string{"ashby", "himalayas", "lever"}) {
		t.Errorf("alerts = %v", got)
	}
	text := d.Text()
	for _, frag := range []string{"6 vagas novas elegíveis", "DevOps Engineer, Gamma", "[verificar local]", "himalayas: 0 vagas em 1 coleta seguida", "lever: 0 vagas", "erro:"} {
		if !strings.Contains(text, frag) {
			t.Errorf("digest text lacks %q:\n%s", frag, text)
		}
	}
	if strings.Contains(text, "Backend Engineer") {
		t.Error("digest lists the US-only job")
	}
	if err := a.MarkDigestSent(clk.Now()); err != nil {
		t.Fatal(err)
	}

	// ---- Round 1: 7h later, job 3 closed, job 4 opened, b2 missing ----
	clk.Advance(7 * time.Hour)
	f.SetRound(1)
	rep, err = a.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gh = reportOf(t, rep, "greenhouse")
	if gh.Gone != 1 || gh.New != 1 || gh.Updated != 3 {
		t.Errorf("greenhouse round 1 = %+v", gh)
	}
	if g, _ := a.Store.GoneAt("greenhouse:acmecloud:3"); !g.Equal(clk.Now()) {
		t.Errorf("job 3 gone_at = %v, want %v", g, clk.Now())
	}
	// Ashby's run was partial (dead board), so b2 may not be marked gone.
	if ash := reportOf(t, rep, "ashby"); ash.Gone != 0 || ash.Err == nil {
		t.Errorf("ashby round 1 = %+v", ash)
	}
	if g, _ := a.Store.GoneAt("ashby:betaworks:b2"); !g.IsZero() {
		t.Error("a partial run marked b2 gone")
	}
	want = []string{
		"hn:gamma:1001",
		"greenhouse:acmecloud:1",
		"greenhouse:acmecloud:4",
		"greenhouse:delta:10",
		"ashby:betaworks:b1",
		"ashby:betaworks:b2",
	}
	if got := feedIDs(t, a); !slices.Equal(got, want) {
		t.Errorf("feed round 1 = %v\nwant           %v", got, want)
	}

	// The next digest covers only what is new since the last one.
	d, err = a.Digest(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if d.TotalJobs != 1 || d.Jobs[0].JobID != "greenhouse:acmecloud:4" {
		t.Errorf("digest round 1 = %+v", d.Jobs)
	}
	for _, al := range d.Alerts {
		if al.Source == "himalayas" && al.ConsecutiveZero != 2 {
			t.Errorf("himalayas consecutive zero = %d, want 2", al.ConsecutiveZero)
		}
	}
	// The YC company keeps its detected ATS across discovery runs.
	if c, _ := a.Store.GetCompany("delta"); c.ATS != "greenhouse" {
		t.Errorf("delta lost its ATS: %+v", c)
	}
}

func TestCollectBadSourceDoesNotStopOthers(t *testing.T) {
	f := newFakeSources(t)
	cfg := f.config()
	cfg.Sources = append([]profile.Source{{Name: "bogus", Enabled: true}}, cfg.Sources...)
	a, _ := newTestApp(t, cfg)
	rep, err := a.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if b := reportOf(t, rep, "bogus"); b.Err == nil {
		t.Error("unknown configured source should fail its run")
	}
	if gh := reportOf(t, rep, "greenhouse"); gh.New == 0 {
		t.Error("greenhouse did not run after the bogus source")
	}
	health, _ := a.Store.SourceHealth()
	if len(health) != 7 {
		t.Errorf("health entries = %d, want 7", len(health))
	}
}

func TestCollectNamedSources(t *testing.T) {
	f := newFakeSources(t)
	a, _ := newTestApp(t, f.config())
	ctx := context.Background()
	rep, err := a.Collect(ctx, "hn", "hn")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Sources) != 1 || rep.Sources[0].New != 1 {
		t.Errorf("rep = %+v", rep.Sources)
	}
	if f.Hits("/gh") != 0 || f.Hits("/yc") != 0 {
		t.Error("only hn should have been fetched")
	}
	var unk *UnknownSourceError
	if _, err := a.Collect(ctx, "nope"); !errors.As(err, &unk) || unk.Name != "nope" {
		t.Errorf("err = %v", err)
	}
	// A named source runs even when disabled, and even when absent from
	// the config (wwr: its default URL is refused by the test client, so
	// the run fails, but it runs and is recorded).
	rep, err = a.Collect(ctx, "remotive", "wwr")
	if err != nil || len(rep.Sources) != 2 || rep.Sources[0].Err == nil || rep.Sources[1].Err == nil {
		t.Errorf("remotive/wwr = %+v, %v", rep.Sources, err)
	}
	if f.Hits("/remotive") != 1 {
		t.Errorf("remotive hits = %d, want 1", f.Hits("/remotive"))
	}
}

func TestCollectCancelled(t *testing.T) {
	f := newFakeSources(t)
	a, _ := newTestApp(t, f.config())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.Collect(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestDiscoverDefaultsToYC(t *testing.T) {
	f := newFakeSources(t)
	cfg := f.config()
	for i := range cfg.Sources {
		cfg.Sources[i].Enabled = false
	}
	a, _ := newTestApp(t, cfg)
	rep, err := a.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Sources) != 1 || rep.Sources[0].Source != "yc" || rep.Sources[0].Detected != 1 {
		t.Errorf("rep = %+v", rep.Sources)
	}
	if n, _ := a.Store.CountCompanies(store.WithATS); n != 1 {
		t.Errorf("companies with ATS = %d", n)
	}
}

func TestDetectPendingBackoff(t *testing.T) {
	f := newFakeSources(t)
	a, clk := newTestApp(t, f.config())
	// No ATS answers for "ghost": greenhouse/ashby 404, lever 500.
	if err := a.Store.UpsertCompany(model.Company{ID: "ghost", Name: "Ghost", Domain: "ghost.dev"}); err != nil {
		t.Fatal(err)
	}
	n, err := a.DetectPending(context.Background(), 10)
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	probes := f.Hits("/gh/v1/boards/ghost")
	if probes == 0 {
		t.Fatal("ghost was not probed")
	}
	// A new App instance reads the remembered failure from the state file.
	b, _ := newTestApp(t, f.config())
	b.Store, b.StatePath, b.Now = a.Store, a.StatePath, clk.Now
	if _, err := b.DetectPending(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if got := f.Hits("/gh/v1/boards/ghost"); got != probes {
		t.Errorf("ghost probed again within the retry window (%d → %d)", probes, got)
	}
	clk.Advance(DetectRetryAfter + time.Hour)
	if _, err := b.DetectPending(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if got := f.Hits("/gh/v1/boards/ghost"); got == probes {
		t.Error("ghost not probed after the retry window")
	}
	if n, _ := b.DetectPending(context.Background(), 0); n != 0 {
		t.Error("limit 0 must probe nothing")
	}
}

func TestApplyBaseURL(t *testing.T) {
	type withBase struct{ BaseURL string }
	type noBase struct{ X int }
	v := &withBase{BaseURL: "https://default"}
	applyBaseURL(v, profile.Source{Params: map[string]string{"base_url": " http://x/ "}})
	if v.BaseURL != "http://x" {
		t.Errorf("base = %q", v.BaseURL)
	}
	applyBaseURL(v, profile.Source{})
	if v.BaseURL != "http://x" {
		t.Error("empty param changed the base")
	}
	applyBaseURL(&noBase{}, profile.Source{Params: map[string]string{"base_url": "http://x"}})
	applyBaseURL(withBase{}, profile.Source{Params: map[string]string{"base_url": "http://x"}})
}

func TestWithRegistrySlugs(t *testing.T) {
	cs := []model.Company{
		{ID: "a", ATS: "greenhouse", ATSSlug: "Acme"},
		{ID: "b", ATS: "lever", ATSSlug: "beta"},
		{ID: "c", ATS: "greenhouse", ATSSlug: "gamma"},
	}
	src := withRegistrySlugs(profile.Source{Name: "greenhouse", Slugs: []string{"acme"}}, cs)
	if !slices.Equal(src.Slugs, []string{"acme", "gamma"}) {
		t.Errorf("slugs = %v", src.Slugs)
	}
	if src := withRegistrySlugs(profile.Source{Name: "hn"}, cs); len(src.Slugs) != 0 {
		t.Errorf("hn got slugs %v", src.Slugs)
	}
}
