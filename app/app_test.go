package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/notify"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/score"
)

func job(id, company, title, family string, req ...string) model.Job {
	return model.Job{
		ID: id, CompanyID: company, Company: strings.ToUpper(company[:1]) + company[1:], Title: title,
		URL: "https://example.com/" + id, Family: family, Seniority: model.SeniorityMid,
		BrazilEligible: model.EligibleYes, ContractType: model.ContractContractor, Currency: "USD",
		SkillsRequired: req, Source: "test",
	}
}

// seed stores three jobs and scores them.
func seed(t *testing.T, a *App) {
	t.Helper()
	jobs := []model.Job{
		job("test:acme:1", "acme", "Platform Engineer", "platform", "go", "kubernetes", "terraform"),
		job("test:beta:2", "beta", "Infra Engineer", "infra", "kubernetes", "aws"),
		job("test:gamma:3", "gamma", "Data Engineer", "data", "python", "kubernetes"),
	}
	jobs[0].SalaryMinUSDYear, jobs[0].SalaryMaxUSDYear = 60000, 80000
	jobs[1].SalaryMinUSDYear, jobs[1].SalaryMaxUSDYear = 90000, 110000
	if _, err := a.Store.UpsertJobs(jobs, a.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := a.Rescore(); err != nil || n != 3 {
		t.Fatalf("rescore n=%d err=%v", n, err)
	}
}

func TestScoreFileSection84(t *testing.T) {
	a, err := New(nil, exampleProfile(t), profile.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	j, sc, err := a.ScoreFile("../testdata/e2e/job_8_4.json")
	if err != nil {
		t.Fatal(err)
	}
	if j.ID != "ashby:acme:3f2c" || sc.Fit != 74 || sc.Readiness != 0 || sc.Decision != score.DecisionApplyNow {
		t.Errorf("job=%s fit=%d readiness=%d decision=%s", j.ID, sc.Fit, sc.Readiness, sc.Decision)
	}
	if !strings.Contains(sc.Breakdown.Summary, "Batem: go (3), kubernetes (2), postgresql (2).") {
		t.Errorf("summary = %q", sc.Breakdown.Summary)
	}
}

func TestParseJobJSONShapes(t *testing.T) {
	a, _ := New(nil, exampleProfile(t), profile.DefaultConfig())
	a.Now = func() time.Time { return t0 }

	_, sc, err := a.ScoreFile("../testdata/e2e/raw_job.json")
	if err != nil {
		t.Fatal(err)
	}
	if sc.Passed() || !slices.ContainsFunc(sc.HardFilterFails, func(s string) bool { return strings.HasPrefix(s, score.FilterEligibility) }) {
		t.Errorf("US-only raw job should fail eligibility: %v", sc.HardFilterFails)
	}

	b, _ := os.ReadFile("../testdata/normalize/ashby_platform.json")
	j, raw, err := a.ParseJobJSON(b)
	if err != nil || !raw || j.Family != model.FamilyPlatform || j.BrazilEligible != model.EligibleYes || !slices.Contains(j.Tags, "early-stage") {
		t.Errorf("wrapper: raw=%v job=%+v err=%v", raw, j, err)
	}

	j, raw, err = a.ParseJobJSON([]byte(`{"title":"X","skills_required":["go"]}`))
	if err != nil || raw || j.BrazilEligible != model.EligibleUnknown {
		t.Errorf("minimal job: raw=%v elig=%q err=%v", raw, j.BrazilEligible, err)
	}
	for _, bad := range []string{`not json`, `{"foo": 1}`, `[1,2]`, `{"raw": 5}`, `{"family": 5}`, `{"external_id": 5}`} {
		if _, _, err := a.ParseJobJSON([]byte(bad)); err == nil {
			t.Errorf("%s: want error", bad)
		}
	}
	if _, _, err := a.ScoreFile("does-not-exist.json"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file err = %v", err)
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	os.WriteFile(cfgPath, []byte("db_path: data.db\n"), 0o644)
	profPath := filepath.Join(dir, "profile.yaml")

	if _, err := Open(cfgPath, profPath, false); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing profile err = %v", err)
	}
	a, err := Open(cfgPath, profPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if a.StatePath != filepath.Join(dir, "data.db.state.json") {
		t.Errorf("state path = %q", a.StatePath)
	}
	a.Close()
	if _, err := os.Stat(filepath.Join(dir, "data.db")); err != nil {
		t.Errorf("db not created next to the config: %v", err)
	}

	os.WriteFile(profPath, []byte("skills: {go: {level: 9}}\n"), 0o644)
	if _, err := Open(cfgPath, profPath, true); err == nil {
		t.Error("invalid profile should fail even when allowed to be missing")
	}
	os.WriteFile(cfgPath, []byte("db_path: [\n"), 0o644)
	if _, err := Open(cfgPath, profPath, true); err == nil {
		t.Error("invalid config should fail")
	}

	for _, c := range []struct{ cfg, db, want string }{
		{"/x/config.yaml", "", "/x/cockpit.db"},
		{"config.yaml", "a.db", "a.db"},
		{"/x/config.yaml", "/abs/a.db", "/abs/a.db"},
		{"/x/config.yaml", ":memory:", ":memory:"},
	} {
		if got := ResolveDBPath(c.cfg, c.db); got != c.want {
			t.Errorf("ResolveDBPath(%q, %q) = %q, want %q", c.cfg, c.db, got, c.want)
		}
	}
}

func TestEffectiveConfigUsesDayRates(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	if a.EffectiveConfig().FX["BRL"] != 5.0 {
		t.Fatal("without saved rates the config rates apply")
	}
	if err := a.fixFX(); err != nil {
		t.Fatal(err)
	}
	// The config changes later the same day: the day's rate stays fixed.
	a.Config.FX = map[string]float64{"USD": 1, "BRL": 6.0}
	if err := a.fixFX(); err != nil {
		t.Fatal(err)
	}
	if got := a.EffectiveConfig().FX["BRL"]; got != 5.0 {
		t.Errorf("same day BRL = %v, want 5 (fixed per day)", got)
	}
	clk.Advance(24 * time.Hour)
	if err := a.fixFX(); err != nil {
		t.Fatal(err)
	}
	if got := a.EffectiveConfig().FX["BRL"]; got != 6.0 {
		t.Errorf("next day BRL = %v, want 6", got)
	}
}

func TestRescoreUsesEvidenceAndInterviews(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	seed(t, a)
	before, _, _ := a.Store.GetScore("test:acme:1")
	if before.Readiness != 0 || before.BiggestGap == "" {
		t.Fatalf("before = %+v", before)
	}

	// Practice counts: readiness rises for every job.
	res, err := a.LogEvidence(model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "two-sum", Minutes: 10})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Counts || !res.NextReview.Equal(clk.Now().Add(24*time.Hour)) || res.Evidence.ID == 0 {
		t.Errorf("log = %+v", res)
	}
	sd, err := a.LogEvidence(model.Evidence{TrackID: model.TrackSystemDesign, ItemID: sdItem(t, a), SelfScore: 4, Minutes: 40})
	if err != nil || !sd.Counts {
		t.Fatalf("system design log = %+v, %v", sd, err)
	}
	after, _, _ := a.Store.GetScore("test:acme:1")
	if after.Readiness <= before.Readiness {
		t.Errorf("readiness %d → %d, want higher", before.Readiness, after.Readiness)
	}

	// A failed attempt (over the time box) is stored but does not count.
	res, err = a.LogEvidence(model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "contains-duplicate", Minutes: 90})
	if err != nil || res.Counts || !res.NextReview.IsZero() {
		t.Errorf("slow attempt = %+v, %v", res, err)
	}
	if _, err := a.LogEvidence(model.Evidence{TrackID: "nope", ItemID: "x"}); err == nil {
		t.Error("unknown track should fail")
	}
	if _, err := a.LogEvidence(model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "nope"}); err == nil {
		t.Error("unknown item should fail")
	}

	// Interviews at acme asked only system design: acme's readiness now
	// follows that track alone, other companies keep the family weights.
	if _, err := a.RecordInterview("test:acme:1", model.TrackSystemDesign); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordInterview("test:acme:1", "cooking"); err == nil {
		t.Error("unknown interview track should fail")
	}
	acme, _, _ := a.Store.GetScore("test:acme:1")
	progress, _ := a.Progress()
	if want := int(100*progress[model.TrackSystemDesign] + 0.5); acme.Readiness != want {
		t.Errorf("acme readiness = %d, want %d (system design only)", acme.Readiness, want)
	}
	d, err := a.JobDetail("test:acme:1")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range d.Loop {
		if (l.Track == model.TrackSystemDesign) != (l.Weight == 1) {
			t.Errorf("loop weight %s = %v", l.Track, l.Weight)
		}
	}
}

func sdItem(t *testing.T, a *App) string {
	t.Helper()
	tr := a.Tracks[model.TrackSystemDesign]
	if tr == nil || len(tr.Items) == 0 {
		t.Fatal("no system design items")
	}
	return tr.Items[0].ID
}

func TestTransitionsAndFollowUps(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	seed(t, a)
	ap, err := a.Transition("test:beta:2", model.StateSaved, "parece bom")
	if err != nil || ap.State != model.StateSaved || len(ap.History) != 2 {
		t.Fatalf("app = %+v, %v", ap, err)
	}
	if _, err := a.Transition("test:beta:2", model.StateOffer, ""); !errors.Is(err, pipeline.ErrInvalidTransition) {
		t.Errorf("saved → offer err = %v", err)
	}
	if _, err := a.Transition("nope", model.StateSaved, ""); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("missing job err = %v", err)
	}
	if _, err := a.Transition("test:beta:2", "flying", ""); !errors.Is(err, pipeline.ErrUnknownState) {
		t.Errorf("unknown state err = %v", err)
	}
	if _, err := a.Transition("test:beta:2", model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	clk.Advance(8 * 24 * time.Hour)
	fu, err := a.FollowUps()
	if err != nil || len(fu) != 1 || fu[0].Title != "Infra Engineer" || !strings.Contains(fu[0].Line(), "Infra Engineer, Beta") {
		t.Errorf("follow-ups = %+v, %v", fu, err)
	}
	d, err := a.Digest(time.Time{})
	if err != nil || len(d.FollowUps) != 1 || d.Empty() {
		t.Errorf("digest follow-ups = %+v, %v", d.FollowUps, err)
	}
}

func TestGaps(t *testing.T) {
	a, _ := newTestApp(t, profile.DefaultConfig())
	seed(t, a)
	// Nothing saved yet: falls back to the feed.
	g, err := a.Gaps()
	if err != nil || g.Basis != "feed" || g.Jobs != 3 {
		t.Fatalf("gaps = %+v, %v", g, err)
	}
	if g.Skills[0].Skill != "kubernetes" || g.Skills[0].Jobs != 3 || g.Skills[0].Share != 1 || g.Skills[0].Level != 2 {
		t.Errorf("top skill = %+v", g.Skills[0])
	}
	a.Transition("test:acme:1", model.StateSaved, "")
	a.Transition("test:beta:2", model.StateSaved, "")
	a.Transition("test:gamma:3", model.StateDismissed, "")
	g, err = a.Gaps()
	if err != nil || g.Basis != "pipeline" || g.Jobs != 2 {
		t.Fatalf("gaps = %+v, %v", g, err)
	}
	// kubernetes 2/2 first; then aws (level 0) before go/terraform at 1/2.
	var names []string
	for _, s := range g.Skills {
		names = append(names, s.Skill)
	}
	if !slices.Equal(names, []string{"kubernetes", "aws", "terraform", "go"}) {
		t.Errorf("skills = %v", names)
	}
	if len(g.Tracks) != len(model.LoopTracks) {
		t.Fatalf("tracks = %d", len(g.Tracks))
	}
	biggest := 0
	for i, tg := range g.Tracks {
		biggest += tg.Biggest
		if i > 0 && tg.Gap > g.Tracks[i-1].Gap {
			t.Error("tracks not sorted by gap")
		}
	}
	if biggest != 2 || g.Tracks[0].Name == "" {
		t.Errorf("biggest counts = %d, first = %+v", biggest, g.Tracks[0])
	}

	empty, _ := newTestApp(t, profile.DefaultConfig())
	if g, err := empty.Gaps(); err != nil || g.Jobs != 0 || g.Skills != nil {
		t.Errorf("empty gaps = %+v, %v", g, err)
	}
}

func TestJobDetailCoverBandsMetrics(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	seed(t, a)
	d, err := a.JobDetail("test:acme:1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Score.Fit == 0 || d.ScoredAt.IsZero() || len(d.Loop) != 5 || d.Application != nil || !strings.Contains(d.Kit, "Platform Engineer at Acme") {
		t.Errorf("detail = %+v", d)
	}
	if !strings.Contains(d.Kit, "linkedin") {
		t.Errorf("kit lacks the profile links:\n%s", d.Kit)
	}
	if _, err := a.JobDetail("nope"); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("err = %v", err)
	}

	letter, err := a.CoverLetter("test:acme:1", "short", "you build developer tools")
	if err != nil || !strings.Contains(letter, "Acme") || !strings.Contains(letter, "go") || !strings.Contains(letter, "you build developer tools") {
		t.Errorf("letter = %q, %v", letter, err)
	}
	if _, err := a.CoverLetter("test:acme:1", "short", ""); err == nil {
		t.Error("missing why should fail")
	}
	if _, err := a.CoverLetter("test:acme:1", "poem", "x"); err == nil || !strings.Contains(err.Error(), "impact") {
		t.Errorf("unknown template err = %v", err)
	}

	bands, err := a.Bands("")
	if err != nil || len(bands) != 2 {
		t.Errorf("bands = %+v, %v", bands, err)
	}
	if bands, _ := a.Bands("infra"); len(bands) != 1 || bands[0].P50 != 100000 {
		t.Errorf("infra bands = %+v", bands)
	}

	a.Transition("test:acme:1", model.StateSaved, "")
	clk.Advance(48 * time.Hour)
	a.Transition("test:acme:1", model.StateApplied, "")
	a.Transition("test:acme:1", model.StateScreening, "")
	a.Transition("test:beta:2", model.StateSaved, "")
	a.Transition("test:beta:2", model.StateApplied, "")
	m, err := a.Metrics()
	if err != nil {
		t.Fatal(err)
	}
	if m.Funnel.Applied != 2 || m.Funnel.Screening != 1 || m.Funnel.ResponseRate != 0.5 {
		t.Errorf("funnel = %+v", m.Funnel)
	}
	if m.MedianTimeToApply != 48*time.Hour || m.AppliedScored != 2 || m.EligibleYes != 3 || m.UnknownShare != 0 || m.NewEligibleWeek != 3 {
		t.Errorf("metrics = %+v", m)
	}
}

func TestTracksTodayStreak(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	st, err := a.TrackStatuses()
	if err != nil || len(st) != len(a.Tracks) {
		t.Fatalf("statuses = %d, %v", len(st), err)
	}
	s, err := a.Today()
	if err != nil || s.NewProblem == nil || s.English == nil {
		t.Errorf("today = %+v, %v", s, err)
	}
	for i := range 3 {
		if _, err := a.LogEvidence(model.Evidence{TrackID: model.TrackEnglish, ItemID: a.Tracks[model.TrackEnglish].Items[0].ID, Minutes: 15, SelfScore: 3}); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			clk.Advance(24 * time.Hour)
		}
	}
	if n, err := a.Streak(); err != nil || n != 3 {
		t.Errorf("streak = %d, %v", n, err)
	}
	// A live coding item solved 2 days ago is due for review now.
	a.LogEvidence(model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "two-sum", Minutes: 10})
	clk.Advance(2 * 24 * time.Hour)
	st, _ = a.TrackStatuses()
	for _, s := range st {
		if s.Track.ID == model.TrackLiveCoding && (s.Done != 1 || len(s.Due) != 1) {
			t.Errorf("live coding = done %d due %d", s.Done, len(s.Due))
		}
	}
	d, _ := a.Digest(time.Time{})
	if d.DueReviews != 1 {
		t.Errorf("due reviews = %d", d.DueReviews)
	}
}

func TestDigestRendering(t *testing.T) {
	d := Digest{
		Since:     t0.Add(-24 * time.Hour),
		Generated: t0,
		TotalJobs: 25,
		Jobs: []DigestJob{{
			JobID: "x", Company: "A&B <Co>", Title: "Eng", URL: "https://x", Fit: 80, Readiness: 65,
			BiggestGap: "english", BiggestGapName: "English", DecisionLabel: "Aplicar agora", VerifyLocation: true,
			Summary: "Batem: go (3).",
		}},
		Alerts:     []SourceAlert{{Source: "hn", LastError: "boom"}, {Source: "wwr"}},
		DueReviews: 1,
		Streak:     1,
	}
	text := d.Text()
	for _, frag := range []string{"25 vagas novas elegíveis", "1. Eng, A&B <Co>", "fit 80 · prontidão 65 · Aplicar agora", "maior lacuna: English", "[verificar local]", "e mais 24 no feed", "hn: erro: boom", "wwr: não saudável", "1 revisão pendentes", "sequência de 1 dia"} {
		if !strings.Contains(text, frag) {
			t.Errorf("text lacks %q:\n%s", frag, text)
		}
	}
	h := d.HTML()
	for _, frag := range []string{"<!DOCTYPE html>", "A&amp;B &lt;Co&gt;", `href="https://x"`, "[verificar local]", "e mais 24 no feed", "hn: erro: boom"} {
		if !strings.Contains(h, frag) {
			t.Errorf("html lacks %q", frag)
		}
	}
	m := d.Message()
	if m.Subject != "Cockpit: 25 vagas novas elegíveis desde 01/12 12:00" || m.Text != text || m.HTML != h {
		t.Errorf("message subject = %q", m.Subject)
	}
	if (Digest{}).Empty() != true || d.Empty() {
		t.Error("Empty is wrong")
	}
	if truncate("abcdef", 3) != "abc…" || truncate("ab", 3) != "ab" {
		t.Error("truncate")
	}
}

type fakeNotifier struct {
	mu   sync.Mutex
	msgs []notify.Message
	err  error
}

func (f *fakeNotifier) Name() string { return "fake" }
func (f *fakeNotifier) Send(_ context.Context, m notify.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.msgs = append(f.msgs, m)
	return nil
}

func TestSendDigest(t *testing.T) {
	a, clk := newTestApp(t, profile.DefaultConfig())
	n := &fakeNotifier{}
	// Nothing new: nothing sent, nothing recorded.
	if _, sent, err := a.SendDigest(context.Background(), n, time.Time{}); sent || err != nil {
		t.Errorf("empty digest sent=%v err=%v", sent, err)
	}
	seed(t, a)
	if _, _, err := a.SendDigest(context.Background(), nil, time.Time{}); !errors.Is(err, notify.ErrNotConfigured) {
		t.Errorf("nil notifier err = %v", err)
	}
	n.err = errors.New("down")
	if _, sent, err := a.SendDigest(context.Background(), n, time.Time{}); sent || err == nil {
		t.Error("failed send must report the error")
	}
	if last, _ := a.LastDigest(); !last.IsZero() {
		t.Error("failed send was recorded")
	}
	n.err = nil
	d, sent, err := a.SendDigest(context.Background(), n, time.Time{})
	if err != nil || !sent || d.TotalJobs != 3 || len(n.msgs) != 1 {
		t.Fatalf("sent=%v err=%v total=%d msgs=%d", sent, err, d.TotalJobs, len(n.msgs))
	}
	last, _ := a.LastDigest()
	if !last.Equal(clk.Now()) {
		t.Errorf("last digest = %v", last)
	}
	// Persisted: a fresh App on the same state file sees it.
	b, _ := newTestApp(t, profile.DefaultConfig())
	b.StatePath = a.StatePath
	if got, _ := b.LastDigest(); !got.Equal(last) {
		t.Errorf("persisted last digest = %v", got)
	}
	// Corrupt state file is an error, not a silent reset.
	os.WriteFile(a.StatePath, []byte("{"), 0o600)
	c, _ := newTestApp(t, profile.DefaultConfig())
	c.StatePath = a.StatePath
	if _, err := c.LastDigest(); err == nil {
		t.Error("corrupt state should fail")
	}
}

func TestEvery(t *testing.T) {
	for in, want := range map[string]time.Duration{"6h": 6 * time.Hour, "": DefaultEvery, "abc": DefaultEvery, "-1h": DefaultEvery, "30m": 30 * time.Minute} {
		if got := Every(profile.Source{Every: in}); got != want {
			t.Errorf("Every(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestSchedulerFakeClock runs the loop for 7 simulated hours with a one
// minute tick: 6h sources run twice, 24h and 720h sources once, and the
// daily digest goes out once.
func TestSchedulerFakeClock(t *testing.T) {
	f := newFakeSources(t)
	a, clk := newTestApp(t, f.config())
	n := &fakeNotifier{}
	a.Notifier = n
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sleeps := 0
	a.Sleep = func(ctx context.Context, d time.Duration) error {
		if d != time.Minute {
			t.Errorf("tick = %v", d)
		}
		sleeps++
		clk.Advance(d)
		return ctx.Err()
	}
	cycles := 0
	var firstDue []string
	a.OnCycle = func(r CycleReport) {
		if cycles == 0 {
			firstDue = r.Due
			if !r.DigestSent || r.Digest == nil || r.CollectErr != nil {
				t.Errorf("first cycle = %+v", r)
			}
		} else if r.DigestSent {
			t.Errorf("digest sent again at cycle %d", cycles)
		}
		cycles++
		if clk.Now().Sub(t0) >= 7*time.Hour {
			cancel()
		}
	}
	if err := a.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(firstDue, []string{"greenhouse", "ashby", "lever", "hn", "himalayas", "yc"}) {
		t.Errorf("first due = %v", firstDue)
	}
	if cycles != 7*60+1 || sleeps != cycles {
		t.Errorf("cycles=%d sleeps=%d", cycles, sleeps)
	}
	health, _ := a.Store.SourceHealth()
	runs := map[string]int{}
	for _, h := range health {
		runs[h.Source] = h.Runs
	}
	want := map[string]int{"greenhouse": 2, "ashby": 2, "lever": 2, "hn": 1, "himalayas": 1, "yc": 1}
	for s, w := range want {
		if runs[s] != w {
			t.Errorf("%s runs = %d, want %d", s, runs[s], w)
		}
	}
	if len(n.msgs) != 1 || !strings.Contains(n.msgs[0].Text, "Platform Engineer") {
		t.Errorf("messages = %d", len(n.msgs))
	}
}

func TestRunWithoutSourcesOrWhenCancelled(t *testing.T) {
	a, _ := newTestApp(t, profile.DefaultConfig())
	if err := a.Run(context.Background()); !errors.Is(err, ErrNoSources) {
		t.Errorf("err = %v", err)
	}
	cfg := profile.DefaultConfig()
	cfg.Sources = []profile.Source{{Name: "hn", Enabled: true, Every: "1h", Params: map[string]string{"base_url": "http://127.0.0.1:1"}}}
	b, _ := newTestApp(t, cfg)
	b.Tick = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	b.OnCycle = func(r CycleReport) { cancel() }
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop on cancel")
	}
}

func TestAlertsSkipDisabledSources(t *testing.T) {
	cfg := profile.DefaultConfig()
	cfg.Sources = []profile.Source{{Name: "hn", Enabled: false}, {Name: "wwr", Enabled: true}}
	a, _ := newTestApp(t, cfg)
	for _, s := range []string{"hn", "wwr", "manual"} {
		id, _ := a.Store.StartRun(s, a.Now())
		a.Store.FinishRun(id, a.Now(), 0, nil)
	}
	al, err := a.Alerts()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range al {
		got = append(got, x.Source)
	}
	if !slices.Equal(got, []string{"manual", "wwr"}) {
		t.Errorf("alerts = %v", got)
	}
}

// TestDigestRecomputesDecision: a score stored under the old fit ×
// readiness rules (or other thresholds) shows the decision Evaluate would
// store today, and the thresholds come from the config.
func TestDigestRecomputesDecision(t *testing.T) {
	a, _ := newTestApp(t, profile.DefaultConfig())
	seed(t, a)
	sc, _, err := a.Store.GetScore("test:acme:1")
	if err != nil {
		t.Fatal(err)
	}
	if want := score.Decide(sc, profile.DefaultDecisionThresholds); sc.Decision != want {
		t.Fatalf("stored decision %q, want %q", sc.Decision, want)
	}
	sc.Decision = "prepare_then_apply" // legacy value
	if err := a.Store.SaveScore(sc, a.Now()); err != nil {
		t.Fatal(err)
	}
	digestDecision := func() string {
		t.Helper()
		d, err := a.Digest(time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range d.Jobs {
			if j.JobID == "test:acme:1" {
				if j.DecisionLabel != score.DecisionLabel(j.Decision) {
					t.Errorf("label %q for %q", j.DecisionLabel, j.Decision)
				}
				return j.Decision
			}
		}
		t.Fatal("job not in digest")
		return ""
	}
	if got, want := digestDecision(), score.Decide(sc, profile.DecisionThresholds{}); got != want {
		t.Errorf("digest decision = %q, want %q", got, want)
	}
	a.Config.Decision = profile.DecisionThresholds{ApplyNowFit: 100, ApplyFit: 100}
	if got := digestDecision(); got != score.DecisionIgnore {
		t.Errorf("fit %d under thresholds 100/100: %q, want ignore", sc.Fit, got)
	}
	a.Config.Decision = profile.DecisionThresholds{ApplyNowFit: 100, ApplyFit: 0}
	if got := digestDecision(); got != score.DecisionApply {
		t.Errorf("fit %d under thresholds 100/0: %q, want apply", sc.Fit, got)
	}
}
