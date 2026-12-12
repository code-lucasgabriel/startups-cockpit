package web

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// withCollect rebuilds the env's handler with a Collect that counts its
// calls and blocks until release is closed.
func (e *env) withCollect(calls *atomic.Int32, release chan struct{}, done chan struct{}) {
	e.t.Helper()
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: e.cfg, Tracks: e.trk,
		Now: func() time.Time { return testNow },
		Collect: func(ctx context.Context) error {
			calls.Add(1)
			<-release
			done <- struct{}{}
			return nil
		}})
	if err != nil {
		e.t.Fatal(err)
	}
	e.h = h
	e.token = e.csrfToken()
}

func TestCollectLampShowsLastCollection(t *testing.T) {
	e := newEnv(t)
	// Never collected: the lamp warns and there is no button without Collect.
	body := e.mustGet("/")
	mustContain(t, body, `class="lamp caution" href="/health" title="Tempo desde a última coleta"`, "<b>COLETA</b>", `<span class="num">nunca</span>`)
	if strings.Contains(body, `action="/collect"`) || strings.Contains(body, `http-equiv="refresh"`) {
		t.Error("button or refresh shown on a server that cannot collect and is idle")
	}

	// Collected 10 days ago: still a warning, with the age.
	id, err := e.st.StartRun("greenhouse", testNow.Add(-240*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.FinishRun(id, testNow.Add(-240*time.Hour+time.Minute), 3, nil); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.mustGet("/"), `class="lamp caution" href="/health"`, `<span class="num">9d</span>`)

	// Collected 2 hours ago: green.
	id, err = e.st.StartRun("greenhouse", testNow.Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.FinishRun(id, testNow.Add(-2*time.Hour), 3, nil); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.mustGet("/"), `class="lamp on" href="/health" title="Tempo desde a última coleta"`, `<span class="num">2h</span>`)
}

func TestCollectRunningInAnotherProcess(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	release, done := make(chan struct{}), make(chan struct{}, 1)
	e.withCollect(&calls, release, done)
	defer close(release)

	// `cockpit collect` started a run that has not finished.
	if _, err := e.st.StartRun("yc", testNow.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	body := e.mustGet("/")
	mustContain(t, body, `class="lamp info busy"`, "<b>COLETANDO</b>", `<span class="num">yc</span>`,
		`disabled title="Uma coleta já está rodando"`, "Coletando…", `<meta http-equiv="refresh" content="10">`)
	// A page with forms never reloads itself.
	if strings.Contains(e.mustGet("/tracks"), `http-equiv="refresh"`) {
		t.Error("tracks page reloads during a collection")
	}
	// The button is refused while the other run goes on.
	rec := e.post("/collect", nil, "Referer", "http://example.com/health")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/health" {
		t.Fatalf("POST /collect = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if calls.Load() != 0 {
		t.Errorf("collect started while another process was collecting")
	}
}

func TestCollectButtonStartsOneCollection(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	release, done := make(chan struct{}), make(chan struct{}, 1)
	e.withCollect(&calls, release, done)

	mustContain(t, e.mustGet("/"), `action="/collect"`, "Coletar agora")
	rec := e.post("/collect", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("POST /collect = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	// While it runs: lamp busy, button disabled, a second click starts nothing.
	mustContain(t, e.mustGet("/"), `class="lamp info busy"`, `<span class="num">agora</span>`, "disabled")
	e.post("/collect", nil)
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("collect never ran")
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("collect ran %d times, want 1", n)
	}
	// Once it ends, the button comes back.
	deadline := time.Now().Add(5 * time.Second)
	for strings.Contains(e.mustGet("/"), "disabled title=") {
		if time.Now().After(deadline) {
			t.Fatal("button still disabled after the collection ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCollectWithoutCollector(t *testing.T) {
	e := newEnv(t)
	if rec := e.post("/collect", nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("POST /collect = %d, want 503", rec.Code)
	}
}

func TestRefererPathStaysLocal(t *testing.T) {
	for _, c := range []struct{ ref, want string }{
		{"", "/"},
		{"http://example.com/jobs/a%2Fb?ok=1", "/jobs/a%2Fb?ok=1"},
		{"http://evil.test/pipeline", "/"},
		{"http://example.com//evil.test", "/"},
	} {
		r, _ := http.NewRequest(http.MethodPost, "http://example.com/collect", nil)
		if c.ref != "" {
			r.Header.Set("Referer", c.ref)
		}
		if got := refererPath(r); got != c.want {
			t.Errorf("refererPath(%q) = %q, want %q", c.ref, got, c.want)
		}
	}
}
