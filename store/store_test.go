package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

var t0 = time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

func openMem(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func job(id, company, title, url string) model.Job {
	return model.Job{
		ID: id, CompanyID: company, Company: company, Title: title, URL: url,
		Location: "Remote", Source: "greenhouse", BrazilEligible: model.EligibleYes,
	}
}

func TestOpenTwiceIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	s, err := Open(path)
	must(t, err)
	must(t, s.UpsertCompany(model.Company{ID: "acme", Name: "Acme"}))
	must(t, s.Close())

	s, err = Open(path)
	must(t, err)
	defer s.Close()
	v, err := s.SchemaVersion()
	must(t, err)
	if v != len(migrations) {
		t.Fatalf("version = %d, want %d", v, len(migrations))
	}
	must(t, s.Migrate())
	if n, _ := s.CountCompanies(AnyATS); n != 1 {
		t.Fatalf("companies after reopen = %d", n)
	}
}

func TestMigrateRejectsNewerSchema(t *testing.T) {
	s := openMem(t)
	_, err := s.DB.Exec(`PRAGMA user_version = 99`)
	must(t, err)
	if err := s.Migrate(); err == nil {
		t.Fatal("want error for newer schema")
	}
}

func TestOpenBadPath(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing", "dir", "c.db")); err == nil {
		t.Fatal("want error")
	}
}

func TestCompanies(t *testing.T) {
	s := openMem(t)
	a := model.Company{ID: "acme", Name: "Acme", Domain: "acme.io", ATS: "greenhouse", ATSSlug: "acme", Tags: []string{"yc", "hq:BR"}, Source: "yc"}
	b := model.Company{ID: "beta", Name: "Beta"}
	must(t, s.UpsertCompany(a))
	must(t, s.UpsertCompany(b))
	if err := s.UpsertCompany(model.Company{Name: "x"}); err == nil {
		t.Fatal("want error for empty id")
	}

	got, err := s.GetCompany("acme")
	must(t, err)
	if !reflect.DeepEqual(got, a) {
		t.Fatalf("got %+v, want %+v", got, a)
	}
	if _, err := s.GetCompany("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}

	b.ATS, b.ATSSlug = "lever", "beta"
	must(t, s.UpsertCompany(b))
	b.ATS = ""
	c := model.Company{ID: "gamma", Name: "Gamma"}
	must(t, s.UpsertCompany(c))

	for _, tc := range []struct {
		f    ATSFilter
		want []string
	}{{AnyATS, []string{"acme", "beta", "gamma"}}, {WithATS, []string{"acme", "beta"}}, {WithoutATS, []string{"gamma"}}} {
		list, err := s.ListCompanies(tc.f)
		must(t, err)
		var ids []string
		for _, c := range list {
			ids = append(ids, c.ID)
		}
		if !reflect.DeepEqual(ids, tc.want) {
			t.Errorf("filter %d: %v, want %v", tc.f, ids, tc.want)
		}
		n, err := s.CountCompanies(tc.f)
		must(t, err)
		if n != len(tc.want) {
			t.Errorf("count %d: %d", tc.f, n)
		}
	}
}

func TestCanonicalURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://Boards.Greenhouse.io/acme/jobs/123/?utm_source=x#apply": "https://boards.greenhouse.io/acme/jobs/123",
		"HTTPS://jobs.lever.co/acme/abc/":                                "https://jobs.lever.co/acme/abc",
		"https://acme.com/careers?gh_jid=42&utm=1":                       "https://acme.com/careers?gh_jid=42",
		"https://acme.com/careers?GH_JID=42":                             "https://acme.com/careers?gh_jid=42",
		"https://news.ycombinator.com/item?id=50716612":                  "https://news.ycombinator.com/item?id=50716612",
		"not a url":      "",
		"":               "",
		"/relative/path": "",
	} {
		if got := CanonicalURL(in); got != want {
			t.Errorf("CanonicalURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDedupKey(t *testing.T) {
	a := model.Job{CompanyID: "Acme", Title: "Senior  Backend Engineer (Go)!", Location: " Remote  LATAM "}
	b := model.Job{CompanyID: "acme", Title: "senior backend engineer - go", Location: "remote latam"}
	if DedupKey(a) != DedupKey(b) || DedupKey(a) != "acme|senior backend engineer go|remote latam" {
		t.Fatalf("%q vs %q", DedupKey(a), DedupKey(b))
	}
	if DedupKey(model.Job{Title: "x"}) != "" || DedupKey(model.Job{CompanyID: "x", Title: "!!"}) != "" {
		t.Fatal("want empty key without company or title")
	}
}

func TestUpsertJobsRoundTripAndUpdate(t *testing.T) {
	s := openMem(t)
	j := job("gh:acme:1", "acme", "Backend Engineer", "https://boards.greenhouse.io/acme/jobs/1")
	j.Family, j.Seniority, j.EligibilityEvidence = model.FamilyBackend, model.SenioritySenior, "LATAM ok"
	j.ContractType, j.Currency, j.SalaryMinUSDYear, j.SalaryMaxUSDYear = model.ContractContractor, "USD", 80000, 120000
	j.SkillsRequired, j.SkillsNice = []string{"go", "postgres"}, []string{"k8s"}
	j.Tags, j.InterviewHints, j.Description = []string{"yc"}, []string{"take-home"}, "desc"

	res, err := s.UpsertJobs([]model.Job{j}, t0)
	must(t, err)
	if res.New != 1 || res.Updated != 0 || !reflect.DeepEqual(res.NewIDs, []string{j.ID}) {
		t.Fatalf("res = %+v", res)
	}
	got, err := s.GetJob(j.ID)
	must(t, err)
	want := j
	want.FirstSeen, want.LastSeen = t0, t0
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if got.FirstSeen.Location() != time.UTC {
		t.Fatal("time not UTC")
	}

	// Seen again with a new title: same id, first_seen kept.
	j.Title = "Senior Backend Engineer"
	t1 := t0.Add(6 * time.Hour)
	res, err = s.UpsertJobs([]model.Job{j}, t1.In(time.FixedZone("BRT", -3*3600)))
	must(t, err)
	if res.New != 0 || res.Updated != 1 || res.NewIDs != nil {
		t.Fatalf("res = %+v", res)
	}
	got, _ = s.GetJob(j.ID)
	if !got.FirstSeen.Equal(t0) || !got.LastSeen.Equal(t1) || got.Title != j.Title {
		t.Fatalf("got %+v", got)
	}

	if _, err := s.GetJob("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.UpsertJobs([]model.Job{{Title: "no id"}}, t0); err == nil {
		t.Fatal("want error for empty id")
	}
}

func TestUpsertJobsKeepsProvidedFirstSeenAndDefaultsEligibility(t *testing.T) {
	s := openMem(t)
	j := job("a", "acme", "Dev", "")
	j.BrazilEligible = ""
	j.FirstSeen = t0.Add(-48 * time.Hour)
	_, err := s.UpsertJobs([]model.Job{j}, t0)
	must(t, err)
	got, _ := s.GetJob("a")
	if !got.FirstSeen.Equal(j.FirstSeen) || got.BrazilEligible != model.EligibleUnknown {
		t.Fatalf("got %+v", got)
	}
}

func TestUpsertJobsDedupByURL(t *testing.T) {
	s := openMem(t)
	orig := job("gh:acme:1", "acme", "Backend Engineer", "https://boards.greenhouse.io/acme/jobs/1")
	orig.BrazilEligible = model.EligibleUnknown
	_, err := s.UpsertJobs([]model.Job{orig}, t0)
	must(t, err)

	dup := job("himalayas:acme:xyz", "acme-inc", "Backend Eng", "https://BOARDS.greenhouse.io/acme/jobs/1/?ref=himalayas")
	dup.Source = "himalayas"
	dup.BrazilEligible, dup.EligibilityEvidence = model.EligibleYes, "Brazil listed"
	dup.SkillsRequired = []string{"go"}
	t1 := t0.Add(time.Hour)
	res, err := s.UpsertJobs([]model.Job{dup}, t1)
	must(t, err)
	if res.New != 0 || res.Duplicates != 1 {
		t.Fatalf("res = %+v", res)
	}
	got, err := s.GetJob(orig.ID)
	must(t, err)
	if got.Source != "greenhouse" || got.Title != orig.Title || !got.FirstSeen.Equal(t0) || !got.LastSeen.Equal(t1) {
		t.Fatalf("stored job changed identity: %+v", got)
	}
	if got.BrazilEligible != model.EligibleYes || got.EligibilityEvidence != "Brazil listed" || !reflect.DeepEqual(got.SkillsRequired, []string{"go"}) {
		t.Fatalf("empty fields not filled: %+v", got)
	}
	// Alias resolves.
	viaAlias, err := s.GetJob(dup.ID)
	must(t, err)
	if viaAlias.ID != orig.ID {
		t.Fatalf("alias -> %s", viaAlias.ID)
	}
	all, _ := s.ListJobs(JobFilter{})
	if len(all) != 1 {
		t.Fatalf("jobs = %d", len(all))
	}

	// The alias is matched again even if its URL changes.
	dup.URL = "https://himalayas.app/jobs/xyz"
	res, err = s.UpsertJobs([]model.Job{dup}, t1)
	must(t, err)
	if res.Duplicates != 1 {
		t.Fatalf("res = %+v", res)
	}
}

func TestUpsertJobsDedupByKeyInSameBatch(t *testing.T) {
	s := openMem(t)
	a := job("lever:acme:1", "acme", "Senior Backend Engineer (Go)", "https://jobs.lever.co/acme/1")
	b := job("hn:acme:99", "acme", "senior backend engineer - go", "https://news.ycombinator.com/item?id=99")
	b.Source = "hn"
	c := job("lever:acme:2", "acme", "Frontend Engineer", "https://jobs.lever.co/acme/2")
	res, err := s.UpsertJobs([]model.Job{a, b, c}, t0)
	must(t, err)
	if res.New != 2 || res.Duplicates != 1 || !reflect.DeepEqual(res.NewIDs, []string{a.ID, c.ID}) {
		t.Fatalf("res = %+v", res)
	}
}

func TestMarkGoneAndReappear(t *testing.T) {
	s := openMem(t)
	a := job("gh:acme:1", "acme", "A", "https://x.io/1")
	b := job("gh:acme:2", "acme", "B", "https://x.io/2")
	other := job("lever:z:1", "z", "C", "https://y.io/1")
	other.Source = "lever"
	_, err := s.UpsertJobs([]model.Job{a, b, other}, t0)
	must(t, err)

	// A duplicate of a, reported under another id by the same source.
	dupA := job("gh:acme:1b", "acme", "A", "https://x.io/1?utm=1")
	_, err = s.UpsertJobs([]model.Job{dupA}, t0)
	must(t, err)

	t1 := t0.Add(24 * time.Hour)
	n, err := s.MarkGone("greenhouse", []string{"gh:acme:1b"}, t1)
	must(t, err)
	if n != 1 {
		t.Fatalf("marked %d, want 1 (only b)", n)
	}
	if g, _ := s.GoneAt(b.ID); !g.Equal(t1) {
		t.Fatalf("b gone_at = %v", g)
	}
	if g, _ := s.GoneAt(a.ID); !g.IsZero() {
		t.Fatalf("a gone (alias not resolved): %v", g)
	}
	if g, _ := s.GoneAt(other.ID); !g.IsZero() {
		t.Fatal("other source touched")
	}
	// Already gone: not marked again.
	n, _ = s.MarkGone("greenhouse", []string{a.ID}, t1.Add(time.Hour))
	if n != 0 {
		t.Fatalf("re-marked %d", n)
	}
	if g, _ := s.GoneAt(b.ID); !g.Equal(t1) {
		t.Fatal("gone_at overwritten")
	}
	// Empty run marks nothing.
	if n, _ := s.MarkGone("lever", nil, t1); n != 0 {
		t.Fatalf("empty run marked %d", n)
	}

	open, _ := s.ListJobs(JobFilter{Sources: []string{"greenhouse"}})
	all, _ := s.ListJobs(JobFilter{Sources: []string{"greenhouse"}, IncludeGone: true})
	if len(open) != 1 || len(all) != 2 {
		t.Fatalf("open=%d all=%d", len(open), len(all))
	}

	// b reappears: gone cleared, first_seen kept.
	t2 := t1.Add(24 * time.Hour)
	_, err = s.UpsertJobs([]model.Job{b}, t2)
	must(t, err)
	if g, _ := s.GoneAt(b.ID); !g.IsZero() {
		t.Fatal("gone_at not cleared")
	}
	got, _ := s.GetJob(b.ID)
	if !got.FirstSeen.Equal(t0) || !got.LastSeen.Equal(t2) {
		t.Fatalf("got %+v", got)
	}
	if _, err := s.GoneAt("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestListJobsFilters(t *testing.T) {
	s := openMem(t)
	mk := func(id, src, fam string, el model.Eligibility, seen time.Time) model.Job {
		j := job(id, "c"+id, "T"+id, "")
		j.Source, j.Family, j.BrazilEligible, j.FirstSeen = src, fam, el, seen
		return j
	}
	jobs := []model.Job{
		mk("1", "gh", model.FamilyBackend, model.EligibleYes, t0),
		mk("2", "gh", model.FamilyData, model.EligibleNo, t0.Add(time.Hour)),
		mk("3", "lever", model.FamilyBackend, model.EligibleUnknown, t0.Add(2*time.Hour)),
		mk("4", "hn", model.FamilyInfra, model.EligibleYes, t0.Add(3*time.Hour)),
	}
	_, err := s.UpsertJobs(jobs, t0.Add(4*time.Hour))
	must(t, err)

	ids := func(f JobFilter) []string {
		t.Helper()
		list, err := s.ListJobs(f)
		must(t, err)
		var out []string
		for _, j := range list {
			out = append(out, j.ID)
		}
		return out
	}
	for name, tc := range map[string]struct {
		f    JobFilter
		want []string
	}{
		"all":      {JobFilter{}, []string{"4", "3", "2", "1"}},
		"since":    {JobFilter{Since: t0.Add(90 * time.Minute)}, []string{"4", "3"}},
		"sources":  {JobFilter{Sources: []string{"gh", "hn"}}, []string{"4", "2", "1"}},
		"families": {JobFilter{Families: []string{model.FamilyBackend}}, []string{"3", "1"}},
		"eligible": {JobFilter{Eligible: []model.Eligibility{model.EligibleYes, model.EligibleUnknown}}, []string{"4", "3", "1"}},
		"limit":    {JobFilter{Limit: 2}, []string{"4", "3"}},
	} {
		if got := ids(tc.f); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}

	yes, no, unk, err := s.EligibilityStats(t0)
	must(t, err)
	if yes != 2 || no != 1 || unk != 1 {
		t.Fatalf("stats = %d %d %d", yes, no, unk)
	}
	yes, no, unk, _ = s.EligibilityStats(t0.Add(150 * time.Minute))
	if yes != 1 || no != 0 || unk != 0 {
		t.Fatalf("stats since = %d %d %d", yes, no, unk)
	}
}

func TestTimeOrderingWithFractions(t *testing.T) {
	// 12:00:00.5 must sort after 12:00:00 even though RFC3339Nano would
	// render the latter shorter.
	s := openMem(t)
	a, b := job("a", "a", "A", ""), job("b", "b", "B", "")
	a.FirstSeen, b.FirstSeen = t0, t0.Add(500*time.Millisecond)
	_, err := s.UpsertJobs([]model.Job{a, b}, t0.Add(time.Second))
	must(t, err)
	list, _ := s.ListJobs(JobFilter{Since: t0.Add(100 * time.Millisecond)})
	if len(list) != 1 || list[0].ID != "b" {
		t.Fatalf("got %+v", list)
	}
}

func sampleScore(id string, fit int, fails ...string) model.Score {
	return model.Score{
		JobID: id, Fit: fit, Readiness: 40, BiggestGap: "system_design", Decision: "apply",
		Breakdown: model.Breakdown{
			Components:    []model.Component{{Name: "skills", Value: 0.8, Weight: 0.4, Weighted: 0.32, Detail: "go, pg"}},
			SkillsMatched: []string{"go"}, SkillsMissing: []string{"rust"}, GoalsMet: []string{"remote"}, Summary: "good",
		},
		HardFilterFails: fails,
		VerifyLocation:  len(fails) == 0 && fit%2 == 1,
	}
}

func TestScoresRoundTrip(t *testing.T) {
	s := openMem(t)
	_, err := s.UpsertJobs([]model.Job{job("a", "a", "A", "")}, t0)
	must(t, err)
	sc := sampleScore("a", 77, "seniority")
	must(t, s.SaveScore(sc, t0))
	got, at, err := s.GetScore("a")
	must(t, err)
	if !reflect.DeepEqual(got, sc) || !at.Equal(t0) {
		t.Fatalf("got %+v at %v", got, at)
	}
	sc = sampleScore("a", 81)
	must(t, s.SaveScore(sc, t0.Add(time.Hour)))
	got, _, _ = s.GetScore("a")
	if !reflect.DeepEqual(got, sc) {
		t.Fatalf("overwrite: %+v", got)
	}
	if _, _, err := s.GetScore("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := s.SaveScore(sampleScore("ghost", 1), t0); err == nil {
		t.Fatal("want foreign key error for unknown job")
	}
}

func TestFeed(t *testing.T) {
	s := openMem(t)
	mk := func(id, fam string, seen time.Time) model.Job {
		j := job(id, "c"+id, "T"+id, "")
		j.Family, j.FirstSeen = fam, seen
		return j
	}
	jobs := []model.Job{
		mk("hi", model.FamilyBackend, t0),                      // fit 90
		mk("tieOld", model.FamilyBackend, t0),                  // fit 70
		mk("tieNew", model.FamilyData, t0.Add(time.Hour)),      // fit 70
		mk("low", model.FamilyBackend, t0.Add(time.Hour)),      // fit 30
		mk("filtered", model.FamilyBackend, t0),                // fit 95, fails
		mk("dismissed", model.FamilyBackend, t0),               // fit 85, dismissed
		mk("gone", model.FamilyBackend, t0),                    // fit 99, gone
		mk("unscored", model.FamilyBackend, t0.Add(time.Hour)), // never in feed
		mk("saved", model.FamilyBackend, t0.Add(2*time.Hour)),  // fit 60, saved
	}
	jobs[6].Source = "lever"
	_, err := s.UpsertJobs(jobs, t0.Add(3*time.Hour))
	must(t, err)
	for id, fit := range map[string]int{"hi": 90, "tieOld": 70, "tieNew": 70, "low": 30, "dismissed": 85, "gone": 99, "saved": 60} {
		must(t, s.SaveScore(sampleScore(id, fit), t0))
	}
	must(t, s.SaveScore(sampleScore("filtered", 95, "eligibility"), t0))
	must(t, s.SaveApplication(model.Application{JobID: "dismissed", State: model.StateDismissed}, t0))
	must(t, s.SaveApplication(model.Application{JobID: "saved", State: model.StateSaved}, t0))
	_, err = s.MarkGone("lever", []string{"other"}, t0.Add(4*time.Hour))
	must(t, err)

	ids := func(f FeedFilter) []string {
		t.Helper()
		items, err := s.Feed(f)
		must(t, err)
		var out []string
		for _, it := range items {
			out = append(out, it.Job.ID)
		}
		return out
	}
	for name, tc := range map[string]struct {
		f    FeedFilter
		want []string
	}{
		"default":   {FeedFilter{}, []string{"hi", "tieNew", "tieOld", "saved", "low"}},
		"filtered":  {FeedFilter{IncludeFiltered: true}, []string{"filtered", "hi", "tieNew", "tieOld", "saved", "low"}},
		"dismissed": {FeedFilter{IncludeDismissed: true}, []string{"hi", "dismissed", "tieNew", "tieOld", "saved", "low"}},
		"newSince":  {FeedFilter{NewSince: t0.Add(30 * time.Minute)}, []string{"tieNew", "saved", "low"}},
		"minFit":    {FeedFilter{MinFit: 65}, []string{"hi", "tieNew", "tieOld"}},
		"family":    {FeedFilter{Family: model.FamilyData}, []string{"tieNew"}},
		"limit":     {FeedFilter{Limit: 2}, []string{"hi", "tieNew"}},
	} {
		if got := ids(tc.f); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}

	items, err := s.Feed(FeedFilter{MinFit: 60})
	must(t, err)
	for _, it := range items {
		want := ""
		if it.Job.ID == "saved" {
			want = model.StateSaved
		}
		if it.State != want {
			t.Errorf("%s state = %q", it.Job.ID, it.State)
		}
		if !reflect.DeepEqual(it.Score.Breakdown, sampleScore("", 0).Breakdown) || it.Score.JobID != it.Job.ID {
			t.Errorf("%s score not round-tripped: %+v", it.Job.ID, it.Score)
		}
	}
}

func TestApplications(t *testing.T) {
	s := openMem(t)
	_, err := s.UpsertJobs([]model.Job{job("a", "a", "A", ""), job("b", "b", "B", ""), job("c", "c", "C", "")}, t0)
	must(t, err)
	a := model.Application{
		JobID: "a", State: model.StateApplied, Notes: "referral",
		History: []model.Transition{
			{From: model.StateNew, To: model.StateSaved, At: t0},
			{From: model.StateSaved, To: model.StateApplied, At: t0.Add(time.Hour), Note: "via ATS"},
		},
		InterviewLog: []string{"system_design"},
	}
	must(t, s.SaveApplication(a, t0.Add(time.Hour)))
	got, err := s.GetApplication("a")
	must(t, err)
	a.UpdatedAt = t0.Add(time.Hour)
	if !reflect.DeepEqual(got, a) {
		t.Fatalf("got  %+v\nwant %+v", got, a)
	}
	must(t, s.SaveApplication(model.Application{JobID: "b", State: model.StateSaved}, t0.Add(2*time.Hour)))
	must(t, s.SaveApplication(model.Application{JobID: "c", State: model.StateDismissed}, t0))

	list, err := s.ListApplications()
	must(t, err)
	if len(list) != 3 || list[0].JobID != "b" || list[1].JobID != "a" || list[2].JobID != "c" {
		t.Fatalf("list = %+v", list)
	}
	list, err = s.ListApplications(model.StateApplied, model.StateSaved)
	must(t, err)
	if len(list) != 2 {
		t.Fatalf("filtered = %+v", list)
	}
	if _, err := s.GetApplication("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := s.SaveApplication(model.Application{JobID: "a"}, t0); err == nil {
		t.Fatal("want error for empty state")
	}
	if err := s.SaveApplication(model.Application{JobID: "ghost", State: model.StateSaved}, t0); err == nil {
		t.Fatal("want foreign key error")
	}
}

func TestEvidence(t *testing.T) {
	s := openMem(t)
	e1 := model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "two-sum", At: t0.Add(time.Hour), Minutes: 25, SelfScore: 4,
		Link: "https://leetcode.com/x", Note: "ok", NextReview: t0.Add(72 * time.Hour)}
	e2 := model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "lru", At: t0}
	e3 := model.Evidence{TrackID: model.TrackSystemDesign, ItemID: "url-shortener", At: t0.Add(30 * time.Minute)}
	var last int64
	for _, e := range []model.Evidence{e1, e2, e3} {
		id, err := s.AddEvidence(e)
		must(t, err)
		if id <= last {
			t.Fatalf("id %d not increasing", id)
		}
		last = id
	}
	if _, err := s.AddEvidence(model.Evidence{TrackID: "x"}); err == nil {
		t.Fatal("want error without item")
	}
	got, err := s.ListEvidence(model.TrackLiveCoding)
	must(t, err)
	e1.ID, e2.ID = 1, 2
	if !reflect.DeepEqual(got, []model.Evidence{e2, e1}) {
		t.Fatalf("got %+v", got)
	}
	all, err := s.ListEvidence("")
	must(t, err)
	if len(all) != 3 || all[1].ItemID != "url-shortener" {
		t.Fatalf("all = %+v", all)
	}
}

func TestSourceHealth(t *testing.T) {
	s := openMem(t)
	run := func(src string, at time.Time, found int, err error) {
		t.Helper()
		id, e := s.StartRun(src, at)
		must(t, e)
		must(t, s.FinishRun(id, at.Add(time.Minute), found, err))
	}
	// greenhouse: healthy.
	run("greenhouse", t0, 0, nil)
	run("greenhouse", t0.Add(time.Hour), 120, nil)
	// lever: two zero runs after a good one.
	run("lever", t0, 50, nil)
	run("lever", t0.Add(time.Hour), 0, nil)
	run("lever", t0.Add(2*time.Hour), 0, nil)
	// hn: last run failed.
	run("hn", t0, 10, nil)
	run("hn", t0.Add(time.Hour), 0, errors.New("http 503"))
	// ashby: only an unfinished run.
	_, err := s.StartRun("ashby", t0)
	must(t, err)

	st, err := s.SourceHealth()
	must(t, err)
	if len(st) != 3 {
		t.Fatalf("statuses = %+v", st)
	}
	by := map[string]SourceStatus{}
	for _, x := range st {
		by[x.Source] = x
	}
	if g := by["greenhouse"]; !g.Healthy || g.LastFound != 120 || g.ConsecutiveZero != 0 || g.Runs != 2 ||
		!g.LastStarted.Equal(t0.Add(time.Hour)) || !g.LastFinished.Equal(t0.Add(61*time.Minute)) {
		t.Errorf("greenhouse = %+v", g)
	}
	if l := by["lever"]; l.Healthy || l.ConsecutiveZero != 2 || l.LastError != "" {
		t.Errorf("lever = %+v", l)
	}
	if h := by["hn"]; h.Healthy || h.LastError != "http 503" || h.ConsecutiveZero != 1 {
		t.Errorf("hn = %+v", h)
	}
	if st[0].Source != "greenhouse" || st[1].Source != "hn" || st[2].Source != "lever" {
		t.Errorf("order = %v", st)
	}
	if err := s.FinishRun(999, t0, 1, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestFX(t *testing.T) {
	s := openMem(t)
	d1 := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 11, 5, 15, 0, 0, 0, time.UTC)
	must(t, s.SaveFX(d1, map[string]float64{"brl": 5.1, "EUR": 0.92}))
	must(t, s.SaveFX(d2, map[string]float64{"BRL": 5.3}))
	must(t, s.SaveFX(d2, map[string]float64{"BRL": 5.25}))

	for _, tc := range []struct {
		on   time.Time
		want map[string]float64
		eff  time.Time
	}{
		{d1, map[string]float64{"BRL": 5.1, "EUR": 0.92}, d1},
		{d1.Add(48 * time.Hour), map[string]float64{"BRL": 5.1, "EUR": 0.92}, d1},
		{d2.Add(-14 * time.Hour), map[string]float64{"BRL": 5.25}, d1.Add(72 * time.Hour)},
		{d2.Add(30 * 24 * time.Hour), map[string]float64{"BRL": 5.25}, d1.Add(72 * time.Hour)},
	} {
		got, eff, err := s.FXOn(tc.on)
		must(t, err)
		if !reflect.DeepEqual(got, tc.want) || !eff.Equal(tc.eff) {
			t.Errorf("FXOn(%v) = %v %v, want %v %v", tc.on, got, eff, tc.want, tc.eff)
		}
	}
	if _, _, err := s.FXOn(d1.Add(-24 * time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestClosedStoreErrors(t *testing.T) {
	s, err := Open(":memory:")
	must(t, err)
	s.Close()
	checks := map[string]error{}
	_, checks["SchemaVersion"] = s.SchemaVersion()
	checks["Migrate"] = s.Migrate()
	checks["UpsertCompany"] = s.UpsertCompany(model.Company{ID: "a"})
	_, checks["GetCompany"] = s.GetCompany("a")
	_, checks["ListCompanies"] = s.ListCompanies(AnyATS)
	_, checks["CountCompanies"] = s.CountCompanies(AnyATS)
	_, checks["UpsertJobs"] = s.UpsertJobs(nil, t0)
	_, checks["MarkGone"] = s.MarkGone("x", []string{"a"}, t0)
	_, checks["GetJob"] = s.GetJob("a")
	_, checks["GoneAt"] = s.GoneAt("a")
	_, checks["ListJobs"] = s.ListJobs(JobFilter{})
	_, _, _, checks["EligibilityStats"] = s.EligibilityStats(t0)
	checks["SaveScore"] = s.SaveScore(model.Score{JobID: "a"}, t0)
	_, _, checks["GetScore"] = s.GetScore("a")
	_, checks["Feed"] = s.Feed(FeedFilter{})
	checks["SaveApplication"] = s.SaveApplication(model.Application{JobID: "a", State: "new"}, t0)
	_, checks["GetApplication"] = s.GetApplication("a")
	_, checks["ListApplications"] = s.ListApplications()
	_, checks["AddEvidence"] = s.AddEvidence(model.Evidence{TrackID: "a", ItemID: "b"})
	_, checks["ListEvidence"] = s.ListEvidence("")
	_, checks["StartRun"] = s.StartRun("x", t0)
	checks["FinishRun"] = s.FinishRun(1, t0, 0, nil)
	_, checks["SourceHealth"] = s.SourceHealth()
	checks["SaveFX"] = s.SaveFX(t0, map[string]float64{"BRL": 5})
	_, _, checks["FXOn"] = s.FXOn(t0)
	for name, err := range checks {
		if err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%s on closed store: err = %v", name, err)
		}
	}
}

func TestCorruptRowsSurfaceErrors(t *testing.T) {
	s := openMem(t)
	_, err := s.UpsertJobs([]model.Job{job("a", "a", "A", "")}, t0)
	must(t, err)
	must(t, s.SaveScore(sampleScore("a", 50), t0))
	must(t, s.SaveApplication(model.Application{JobID: "a", State: "saved"}, t0))
	_, err = s.AddEvidence(model.Evidence{TrackID: "t", ItemID: "i", At: t0})
	must(t, err)
	id, _ := s.StartRun("x", t0)
	must(t, s.FinishRun(id, t0, 1, nil))
	for _, q := range []string{
		`UPDATE jobs SET tags = '{bad'`,
		`UPDATE scores SET breakdown = '{bad'`,
		`UPDATE applications SET history = '{bad'`,
		`UPDATE evidence SET at = 'yesterday'`,
		`UPDATE collector_runs SET started_at = 'nope'`,
		`UPDATE companies SET tags = '{bad'`,
	} {
		_, err := s.DB.Exec(q)
		must(t, err)
	}
	must(t, s.UpsertCompany(model.Company{ID: "c", Name: "C"}))
	_, err = s.DB.Exec(`UPDATE companies SET tags = '{bad'`)
	must(t, err)

	if _, err := s.GetJob("a"); err == nil {
		t.Error("GetJob: want decode error")
	}
	if _, err := s.ListJobs(JobFilter{}); err == nil {
		t.Error("ListJobs: want decode error")
	}
	if _, _, err := s.GetScore("a"); err == nil {
		t.Error("GetScore: want decode error")
	}
	if _, err := s.Feed(FeedFilter{}); err == nil {
		t.Error("Feed: want decode error")
	}
	if _, err := s.GetApplication("a"); err == nil {
		t.Error("GetApplication: want decode error")
	}
	if _, err := s.ListApplications(); err == nil {
		t.Error("ListApplications: want decode error")
	}
	if _, err := s.ListEvidence(""); err == nil {
		t.Error("ListEvidence: want time error")
	}
	if _, err := s.SourceHealth(); err == nil {
		t.Error("SourceHealth: want time error")
	}
	if _, err := s.ListCompanies(AnyATS); err == nil {
		t.Error("ListCompanies: want decode error")
	}
	// A duplicate of a corrupt stored job cannot be merged.
	dup := job("b", "a", "A", "")
	if _, err := s.UpsertJobs([]model.Job{dup}, t0); err == nil {
		t.Error("UpsertJobs merge: want decode error")
	}
}

// HN jobs share one URL path and differ only by ?id=; they must not be
// merged as duplicates.
func TestHNJobsDoNotCollapse(t *testing.T) {
	s := openMem(t)
	a := job("hn:a:1", "a", "Backend Engineer", "")
	a.URL = "https://news.ycombinator.com/item?id=1"
	b := job("hn:b:2", "b", "Frontend Engineer", "")
	b.URL = "https://news.ycombinator.com/item?id=2"
	res, err := s.UpsertJobs([]model.Job{a, b}, t0)
	must(t, err)
	if res.New != 2 || res.Duplicates != 0 {
		t.Fatalf("result = %+v, want 2 new", res)
	}
}

func TestActiveRuns(t *testing.T) {
	s := openMem(t)
	// Finished: not active.
	id, err := s.StartRun("greenhouse", t0)
	must(t, err)
	must(t, s.FinishRun(id, t0.Add(time.Minute), 5, nil))
	// Unfinished but older than the window: a crashed run, not active.
	_, err = s.StartRun("lever", t0.Add(-3*time.Hour))
	must(t, err)
	// Two unfinished runs in the window: newest first.
	_, err = s.StartRun("yc", t0.Add(time.Minute))
	must(t, err)
	_, err = s.StartRun("hn", t0.Add(2*time.Minute))
	must(t, err)

	got, err := s.ActiveRuns(t0.Add(-time.Hour))
	must(t, err)
	if len(got) != 2 || got[0] != "hn" || got[1] != "yc" {
		t.Errorf("active = %v, want [hn yc]", got)
	}
}
