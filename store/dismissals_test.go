package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// A database created by the first release (schema version 1), with data in
// it, must upgrade in place and keep its rows.
func TestMigrateFromV1KeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	raw, err := sql.Open("sqlite", path)
	must(t, err)
	_, err = raw.Exec(migrations[0])
	must(t, err)
	_, err = raw.Exec(`PRAGMA user_version = 1`)
	must(t, err)
	now := fmtTime(t0)
	_, err = raw.Exec(`INSERT INTO jobs (id, company_id, company, title, first_seen, last_seen) VALUES ('j1', 'acme', 'Acme', 'Platform Engineer', ?, ?)`, now, now)
	must(t, err)
	_, err = raw.Exec(`INSERT INTO applications (job_id, state, updated_at) VALUES ('j1', 'dismissed', ?)`, now)
	must(t, err)
	must(t, raw.Close())

	s, err := Open(path)
	must(t, err)
	defer s.Close()
	v, err := s.SchemaVersion()
	must(t, err)
	if v != len(migrations) || v < 2 {
		t.Fatalf("version = %d, want %d", v, len(migrations))
	}
	if a, err := s.GetApplication("j1"); err != nil || a.State != model.StateDismissed {
		t.Fatalf("old application lost: %+v %v", a, err)
	}
	// Old dismissals have no reason: nothing to learn from, nothing breaks.
	if ds, err := s.ListDismissals(); err != nil || len(ds) != 0 {
		t.Fatalf("dismissals after upgrade = %v %v", ds, err)
	}
	must(t, s.SaveDismissal(model.Dismissal{JobID: "j1", Reason: model.ReasonArea, At: t0}))
}

func TestDismissalsRoundTrip(t *testing.T) {
	s := openMem(t)
	_, err := s.UpsertJobs([]model.Job{job("a", "acme", "Backend", "https://x/a"), job("b", "beta", "Infra", "https://x/b")}, t0)
	must(t, err)
	da := model.Dismissal{JobID: "a", Reason: model.ReasonStack, CompanyID: "acme", Company: "Acme",
		Family: model.FamilyBackend, Seniority: model.SenioritySenior, Skills: []string{"java", "spring"}, At: t0.Add(time.Hour)}
	db := model.Dismissal{JobID: "b", Reason: model.ReasonArea, Family: model.FamilyInfra, At: t0}
	must(t, s.SaveDismissal(da))
	must(t, s.SaveDismissal(db))
	got, err := s.ListDismissals()
	must(t, err)
	if !reflect.DeepEqual(got, []model.Dismissal{db, da}) {
		t.Fatalf("dismissals = %+v", got)
	}
	// Dismissing again replaces the reason.
	da.Reason = model.ReasonOther
	must(t, s.SaveDismissal(da))
	got, _ = s.ListDismissals()
	if len(got) != 2 || got[1].Reason != model.ReasonOther {
		t.Fatalf("after replace = %+v", got)
	}
	if err := s.SaveDismissal(model.Dismissal{JobID: "a", At: t0}); err == nil {
		t.Error("empty reason must fail")
	}
	if err := s.SaveDismissal(model.Dismissal{JobID: "ghost", Reason: model.ReasonArea, At: t0}); err == nil {
		t.Error("unknown job must fail")
	}
}

func TestMutedCompaniesLeaveTheFeed(t *testing.T) {
	s := openMem(t)
	a := job("a", "acme", "Backend", "https://x/a")
	b := job("b", "", "Infra", "https://x/b")
	b.Company = "Beta Corp"
	c := job("c", "gamma", "Data", "https://x/c")
	_, err := s.UpsertJobs([]model.Job{a, b, c}, t0)
	must(t, err)
	for _, id := range []string{"a", "b", "c"} {
		must(t, s.SaveScore(sampleScore(id, 70), t0))
	}
	if CompanyKey(b) != "beta corp" || CompanyKey(model.Job{CompanyID: " Acme "}) != "acme" {
		t.Fatalf("keys = %q", CompanyKey(b))
	}
	must(t, s.MuteCompany(model.MutedCompany{Key: CompanyKey(a), Name: "Acme", JobID: "a", At: t0}))
	must(t, s.MuteCompany(model.MutedCompany{Key: CompanyKey(b), Name: "Beta Corp", JobID: "b", At: t0.Add(time.Hour)}))
	must(t, s.MuteCompany(model.MutedCompany{Key: CompanyKey(a), Name: "again", At: t0.Add(2 * time.Hour)}))

	ids := func(f FeedFilter) string {
		items, err := s.Feed(f)
		must(t, err)
		var out []string
		for _, it := range items {
			out = append(out, it.Job.ID)
		}
		slices.Sort(out)
		return fmt.Sprint(out)
	}
	if got := ids(FeedFilter{}); got != "[c]" {
		t.Fatalf("feed with mutes = %s, want [c]", got)
	}
	if got := ids(FeedFilter{IncludeDismissed: true}); got != "[a b c]" {
		t.Fatalf("feed including dismissed = %s", got)
	}
	muted, err := s.ListMutedCompanies()
	must(t, err)
	if len(muted) != 2 || muted[0].Key != "beta corp" || muted[1].Name != "Acme" {
		t.Fatalf("muted = %+v", muted)
	}
	ok, err := s.UnmuteCompany("acme")
	must(t, err)
	if !ok {
		t.Fatal("unmute reported nothing removed")
	}
	if ok, _ := s.UnmuteCompany("acme"); ok {
		t.Error("second unmute must report false")
	}
	if got := ids(FeedFilter{}); got != "[a c]" {
		t.Fatalf("feed after undo = %s", got)
	}
	if err := s.MuteCompany(model.MutedCompany{At: t0}); err == nil {
		t.Error("empty key must fail")
	}
}

func TestIgnoredSuggestions(t *testing.T) {
	s := openMem(t)
	must(t, s.IgnoreSuggestion("avoid:java", t0))
	must(t, s.IgnoreSuggestion("avoid:java", t0))
	got, err := s.IgnoredSuggestions()
	must(t, err)
	if !reflect.DeepEqual(got, map[string]bool{"avoid:java": true}) {
		t.Fatalf("ignored = %v", got)
	}
	if err := s.IgnoreSuggestion("", t0); err == nil {
		t.Error("empty id must fail")
	}
}
