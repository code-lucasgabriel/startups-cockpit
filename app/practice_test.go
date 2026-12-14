package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestSyncPractice(t *testing.T) {
	// Fake LeetCode (public) and Codeforces on one server.
	day := t0.Add(-10 * 24 * time.Hour).Unix()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/graphql/":
			io.WriteString(w, `{"data":{"matchedUser":{"submitStatsGlobal":{"acSubmissionNum":[
{"difficulty":"All","count":200},{"difficulty":"Easy","count":50},{"difficulty":"Medium","count":120},{"difficulty":"Hard","count":30}]}},
"recentAcSubmissionList":[{"titleSlug":"two-sum","timestamp":"`+strconv.FormatInt(day, 10)+`"},{"titleSlug":"3sum","timestamp":"`+strconv.FormatInt(day, 10)+`"}]}}`)
		case "/api/user.status":
			http.Error(w, `{"status":"FAILED"}`, http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	cfg := profile.DefaultConfig()
	cfg.Sources = []profile.Source{{Name: PracticeSource, Params: map[string]string{"leetcode_url": srv.URL, "codeforces_url": srv.URL}}}
	a, clk := newTestApp(t, cfg)
	if due, err := a.PracticeDue(); err != nil || due {
		t.Fatalf("due with no account = %v, %v", due, err)
	}

	// Nothing connected: a full collection does not run the practice source.
	srcs, err := a.selectSources(nil)
	if err != nil || slices.ContainsFunc(srcs, func(s profile.Source) bool { return s.Name == PracticeSource }) {
		t.Fatalf("sources without accounts = %v, %v", srcs, err)
	}
	before, err := a.Progress()
	if err != nil {
		t.Fatal(err)
	}

	must(t, a.Store.SavePracticeAccount("leetcode", "me", "", false))
	must(t, a.Store.SavePracticeAccount("codeforces", "ghost", "", false))
	srcs, _ = a.selectSources(nil)
	if !slices.ContainsFunc(srcs, func(s profile.Source) bool { return s.Name == PracticeSource }) {
		t.Fatal("full collection skips the connected accounts")
	}

	rep, err := a.Collect(context.Background(), PracticeSource)
	if err != nil {
		t.Fatal(err)
	}
	if rep.NewSolves() != 2 || rep.NewJobs() != 0 {
		t.Errorf("solves %d, jobs %d: solves are not jobs", rep.NewSolves(), rep.NewJobs())
	}
	r := rep.Sources[0]
	// LeetCode synced, Codeforces failed; the failure does not undo the rest.
	if r.Found != 1 || r.New != 2 || r.Err == nil || !strings.Contains(r.Err.Error(), "não encontrado") {
		t.Fatalf("report = %+v", r)
	}
	ev, _ := a.Store.ListEvidence(model.TrackLiveCoding)
	if len(ev) != 2 || ev[0].Source != "leetcode" {
		t.Fatalf("evidence = %+v", ev)
	}
	accts, _ := a.Store.ListPracticeAccounts()
	for _, ac := range accts {
		switch ac.Platform {
		case "leetcode":
			if ac.Solved != 200 || ac.Points != 50+240+90 || ac.SyncedAt.IsZero() || ac.SyncError != "" {
				t.Errorf("leetcode = %+v", ac)
			}
		case "codeforces":
			if ac.SyncError == "" || !ac.SyncedAt.IsZero() {
				t.Errorf("codeforces = %+v", ac)
			}
		}
	}
	after, err := a.Progress()
	if err != nil {
		t.Fatal(err)
	}
	if after[model.TrackLiveCoding] <= before[model.TrackLiveCoding] {
		t.Errorf("live coding progress %v → %v, want higher", before[model.TrackLiveCoding], after[model.TrackLiveCoding])
	}

	// Syncing again adds nothing new.
	rep, _ = a.Collect(context.Background(), PracticeSource)
	if rep.Sources[0].New != 0 {
		t.Errorf("second sync added %d", rep.Sources[0].New)
	}

	// It is due again PracticeEvery after the last sync, even one that
	// failed (Codeforces here): a broken account is not retried every minute.
	due, err := a.DueSources()
	if err != nil || slices.Contains(due, PracticeSource) {
		t.Errorf("due right after a sync = %v, %v", due, err)
	}
	if ok, err := a.PracticeDue(); err != nil || ok {
		t.Errorf("practice due right after a sync = %v, %v", ok, err)
	}
	clk.Advance(PracticeEvery)
	if ok, err := a.PracticeDue(); err != nil || !ok {
		t.Errorf("practice due after %v = %v, %v", PracticeEvery, ok, err)
	}
	if due, _ := a.DueSources(); !slices.Contains(due, PracticeSource) {
		t.Errorf("scheduler due = %v", due)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
