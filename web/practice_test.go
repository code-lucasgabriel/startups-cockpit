package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestPracticeAccountsSection(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/tracks")
	mustContain(t, body, `id="contas"`, `action="/practice/leetcode"`, `action="/practice/codeforces"`, `action="/practice/cses"`,
		"LEETCODE_SESSION", "PHPSESSID", "Conectar")
	if strings.Contains(body, "Desconectar") || strings.Contains(body, "Com contas de prática") {
		t.Error("disconnected page shows connected-only parts")
	}
}

func TestSaveAccountKeepsCookieOffThePage(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	done := make(chan struct{}, 1)
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: e.cfg, Tracks: e.trk, Now: func() time.Time { return testNow },
		SyncPractice: func(context.Context) error { calls.Add(1); done <- struct{}{}; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h
	e.token = e.csrfToken()

	rec := e.post("/practice/leetcode", url.Values{"handle": {"me"}, "secret": {"top-secret-cookie"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/tracks#contas" {
		t.Fatalf("save = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("saving did not start a sync")
	}
	accts, _ := e.st.ListPracticeAccounts()
	if len(accts) != 1 || accts[0].Handle != "me" || accts[0].Secret != "top-secret-cookie" {
		t.Fatalf("accounts = %+v", accts)
	}
	body := e.mustGet("/tracks")
	if strings.Contains(body, "top-secret-cookie") {
		t.Fatal("the cookie is echoed in the page")
	}
	mustContain(t, body, `value="me"`, "salvo · cole outro para trocar", "aguardando sincronização", "Desconectar", "apagar o cookie salvo")

	// Saving the handle again with an empty cookie field keeps the cookie.
	e.post("/practice/leetcode", url.Values{"handle": {"me2"}})
	<-done
	accts, _ = e.st.ListPracticeAccounts()
	if accts[0].Handle != "me2" || accts[0].Secret != "top-secret-cookie" {
		t.Errorf("after handle change = %+v", accts[0])
	}
	// The clear box drops it.
	e.post("/practice/leetcode", url.Values{"handle": {"me2"}, "clear_secret": {"1"}})
	<-done
	accts, _ = e.st.ListPracticeAccounts()
	if accts[0].Secret != "" {
		t.Errorf("cookie not cleared")
	}

	// Disconnect.
	if rec := e.post("/practice/leetcode/delete", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("delete = %d", rec.Code)
	}
	if accts, _ = e.st.ListPracticeAccounts(); len(accts) != 0 {
		t.Errorf("accounts after delete = %+v", accts)
	}
}

func TestSaveAccountValidation(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		path string
		form url.Values
		want int
		msg  string
	}{
		{"/practice/topcoder", url.Values{"handle": {"x"}}, http.StatusNotFound, "Plataforma desconhecida"},
		{"/practice/codeforces", url.Values{"handle": {"a b"}}, http.StatusUnprocessableEntity, "Usuário inválido"},
		{"/practice/cses", url.Values{"secret": {"a\nb"}}, http.StatusUnprocessableEntity, "uma linha"},
		{"/practice/cses", url.Values{"secret": {strings.Repeat("x", maxSecretLen+1)}}, http.StatusUnprocessableEntity, "longo demais"},
	} {
		rec := e.post(c.path, c.form)
		if rec.Code != c.want || !strings.Contains(rec.Body.String(), c.msg) {
			t.Errorf("POST %s %v = %d, want %d with %q", c.path, c.form, rec.Code, c.want, c.msg)
		}
	}
	if accts, _ := e.st.ListPracticeAccounts(); len(accts) != 0 {
		t.Errorf("invalid input saved: %+v", accts)
	}
}

func TestImportedSolvesShowOnTracks(t *testing.T) {
	e := newEnv(t)
	if _, err := e.st.MergeImported([]model.Evidence{{TrackID: model.TrackLiveCoding, ItemID: "two-sum",
		At: testNow.Add(-time.Hour), Source: "leetcode", Note: "aceito no LeetCode"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SavePracticeAccount("leetcode", "me", "", false); err != nil {
		t.Fatal(err)
	}
	if err := e.st.RecordPracticeSync("leetcode", testNow, 300, 600, 0, "", nil); err != nil {
		t.Fatal(err)
	}
	body := e.mustGet("/tracks")
	mustContain(t, body, "via LeetCode", "Com contas de prática", "100% de amplitude", "300 problemas resolvidos", "sincronizado")
}

func TestSyncPracticeNow(t *testing.T) {
	e := newEnv(t)
	done := make(chan struct{}, 1)
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: e.cfg, Tracks: e.trk, Now: func() time.Time { return testNow },
		SyncPractice: func(context.Context) error { done <- struct{}{}; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h
	e.token = e.csrfToken()
	if strings.Contains(e.mustGet("/tracks"), "Sincronizar agora") {
		t.Error("sync button shown with no account connected")
	}
	if err := e.st.SavePracticeAccount("codeforces", "me", "", false); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.mustGet("/tracks"), `action="/practice/sync"`, "Sincronizar agora")
	rec := e.post("/practice/sync", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/tracks#contas" {
		t.Fatalf("sync = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the button did not start a sync")
	}
}

func TestPracticeLoopSyncsWhenDue(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var due atomic.Bool
	synced := make(chan struct{}, 10)
	s := &server{d: Deps{Store: e.st,
		PracticeDue:  func() (bool, error) { return due.Load(), nil },
		SyncPractice: func(context.Context) error { synced <- struct{}{}; return nil }}}
	ended := make(chan struct{})
	go func() { s.practiceLoop(ctx, 5*time.Millisecond); close(ended) }()
	select {
	case <-synced:
		t.Fatal("synced while not due")
	case <-time.After(50 * time.Millisecond):
	}
	due.Store(true)
	select {
	case <-synced:
	case <-time.After(5 * time.Second):
		t.Fatal("did not sync once due")
	}
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("loop did not stop with its context")
	}
}
