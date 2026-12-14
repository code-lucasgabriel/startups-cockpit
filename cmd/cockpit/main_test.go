package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/notify"
)

var update = flag.Bool("update", false, "rewrite golden files")

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// localOnly refuses any request off the loopback address: no real network
// in tests.
type localOnly struct{}

func (localOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if h := r.URL.Hostname(); h != "127.0.0.1" && h != "localhost" {
		return nil, fmt.Errorf("test: network access to %s refused", h)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func testClient() *collectors.Client {
	c := collectors.NewClient("cockpit-test")
	c.HTTP = &http.Client{Transport: localOnly{}, Timeout: 10 * time.Second}
	c.MinGap, c.HostGap, c.MaxRetries = 0, nil, 0
	return c
}

type fakeNotifier struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (f *fakeNotifier) Name() string { return "fake" }
func (f *fakeNotifier) Send(_ context.Context, m notify.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, m)
	return nil
}

// harness runs the CLI in a temp dir with a fake clock.
type harness struct {
	t        *testing.T
	dir      string
	cfg      string
	prof     string
	now      time.Time
	notifier notify.Notifier
	listen   func(string, http.Handler) error
	ctx      context.Context
	sleep    func(context.Context, time.Duration) error
}

func newHarness(t *testing.T, configYAML string) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{t: t, dir: dir, cfg: filepath.Join(dir, "config.yaml"), prof: filepath.Join(dir, "profile.yaml"), now: t0}
	if configYAML != "" {
		if err := os.WriteFile(h.cfg, []byte(configYAML), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile("../../config/profile.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.prof, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *harness) run(args ...string) (int, string, string) {
	h.t.Helper()
	var out, errb bytes.Buffer
	c := newCLI(&out, &errb)
	c.now = func() time.Time { return h.now }
	c.getenv = func(string) string { return "" }
	c.client = testClient()
	c.notifier = h.notifier
	c.listen = h.listen
	c.sleep = h.sleep
	c.ctx = h.ctx
	if c.ctx == nil {
		c.ctx = context.Background()
	}
	code := c.run(append([]string{"-config", h.cfg, "-profile", h.prof}, args...))
	return code, out.String(), errb.String()
}

// must runs a command that must succeed and returns its stdout.
func (h *harness) must(args ...string) string {
	h.t.Helper()
	code, out, errs := h.run(args...)
	if code != exitOK {
		h.t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, code, out, errs)
	}
	return out
}

func (h *harness) expect(code int, args ...string) string {
	h.t.Helper()
	got, out, errs := h.run(args...)
	if got != code {
		h.t.Errorf("%v: exit %d, want %d\nstdout: %s\nstderr: %s", args, got, code, out, errs)
	}
	return out + errs
}

func contains(t *testing.T, out string, frags ...string) {
	t.Helper()
	for _, f := range frags {
		if !strings.Contains(out, f) {
			t.Errorf("output lacks %q:\n%s", f, out)
		}
	}
}

func TestExamplesInSync(t *testing.T) {
	for _, name := range []string{"config.example.yaml", "profile.example.yaml"} {
		want, err := os.ReadFile("../../config/" + name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := examples.ReadFile("examples/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("cmd/cockpit/examples/%s differs from config/%s: copy it again", name, name)
		}
	}
}

func TestInit(t *testing.T) {
	dir := t.TempDir()
	cfg, prof := filepath.Join(dir, "sub", "config.yaml"), filepath.Join(dir, "profile.yaml")
	var out bytes.Buffer
	c := newCLI(&out, &out)
	if code := c.run([]string{"-config", cfg, "-profile", prof, "init"}); code != exitOK {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	contains(t, out.String(), "criado "+cfg, "criado "+prof)
	os.WriteFile(prof, []byte("name: Eu\n"), 0o644)
	out.Reset()
	c = newCLI(&out, &out)
	if code := c.run([]string{"-config", cfg, "-profile", prof, "init"}); code != exitOK {
		t.Fatal(out.String())
	}
	contains(t, out.String(), cfg+" já existe", prof+" já existe")
	if b, _ := os.ReadFile(prof); string(b) != "name: Eu\n" {
		t.Error("init overwrote the profile")
	}
	if code := newCLI(&out, &out).run([]string{"-config", cfg, "init", "x"}); code != exitUsage {
		t.Errorf("init with args exit %d", code)
	}
}

// TestScoreGolden reproduces plan section 8.4 (fit 74) through the CLI.
func TestScoreGolden(t *testing.T) {
	h := newHarness(t, "")
	out := h.must("score", "../../testdata/e2e/job_8_4.json")
	golden := "../../testdata/e2e/score_8_4.golden"
	if *update {
		os.WriteFile(golden, []byte(out), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if out != string(want) {
		t.Errorf("score output differs from %s:\n--- got\n%s\n--- want\n%s", golden, out, want)
	}
	contains(t, out, "Fit: 74/100")

	// Flags after the file work too.
	js := h.must("score", "../../testdata/e2e/job_8_4.json", "-json")
	var sc model.Score
	if err := json.Unmarshal([]byte(js), &sc); err != nil || sc.Fit != 74 || len(sc.Breakdown.Components) != 5 {
		t.Errorf("json = %+v, %v", sc, err)
	}
	// Score never creates the database.
	if _, err := os.Stat(filepath.Join(h.dir, "cockpit.db")); err == nil {
		t.Error("score created a database")
	}

	h.expect(exitUsage, "score")
	h.expect(exitUsage, "score", "a.json", "b.json")
	h.expect(exitUsage, "score", "-bogus", "a.json")
	h.expect(exitRuntime, "score", "missing.json")
	os.Remove(h.prof)
	contains(t, h.expect(exitRuntime, "score", "../../testdata/e2e/job_8_4.json"), "cockpit init")
}

func TestUsageErrors(t *testing.T) {
	h := newHarness(t, "")
	h.expect(exitUsage)
	contains(t, h.expect(exitUsage, "fly"), "comando desconhecido")
	contains(t, h.must("help"), "comandos:", "serve")
	contains(t, h.must("help", "feed"), "-min-fit")
	h.expect(exitUsage, "help", "fly")
	contains(t, h.must("feed", "-h"), "uso: cockpit feed")
	var out bytes.Buffer
	if code := newCLI(&out, &out).run([]string{"-nope"}); code != exitUsage {
		t.Errorf("bad global flag exit %d", code)
	}
	if code := newCLI(&out, &out).run([]string{"-h"}); code != exitOK {
		t.Errorf("-h exit %d", code)
	}
	for _, args := range [][]string{
		{"feed", "x"}, {"feed", "-min-fit", "200"}, {"job"}, {"app"}, {"app", "x", "flying"}, {"app", "list", "flying"},
		{"interview", "x"}, {"interview", "x", "cooking"}, {"log", "x"}, {"log", "a", "b", "-score", "9"},
		{"calc"}, {"calc", "-usd", "1", "-brl", "1"}, {"compare", "-usd-month", "1"}, {"cover", "x"},
		{"cover", "x", "-why", "y", "-template", "poem"}, {"serve", "-addr", "nope"}, {"digest", "-since", "-1h"},
		{"rescore", "x"}, {"renormalize", "x"}, {"tracks", "x"}, {"checklist", "x"}, {"bands", "x"},
	} {
		h.expect(exitUsage, args...)
	}
}

func TestFeedOnEmptyDB(t *testing.T) {
	h := newHarness(t, "")
	contains(t, h.must("feed"), "Feed vazio")
	contains(t, h.must("collect"), "Nenhuma fonte habilitada")
	contains(t, h.must("health"), "Nenhuma fonte configurada")
	contains(t, h.must("bands"), "Nenhuma vaga com salário")
	contains(t, h.must("app", "list"), "Nenhuma candidatura")
	contains(t, h.must("followups"), "Nenhum follow-up")
	contains(t, h.must("gaps"), "Sem vagas")
	contains(t, h.must("digest"), "0 vagas novas elegíveis")
	contains(t, h.must("metrics"), "vagas coletadas: 0")
	contains(t, h.must("checklist"), "Checklist de contrato", "advogado")
	contains(t, h.must("calc", "-usd", "3000"), "15.000", "180.000", "Só conversão")
	contains(t, h.must("calc", "-brl", "10000"), "2.000")
	contains(t, h.must("compare", "-usd-month", "3000", "-clt-month", "12000"), "Contractor", "CLT", "Consulte um contador")
	contains(t, h.expect(exitRuntime, "digest", "-send"), "nenhum canal")
	h.expect(exitRuntime, "job", "nope")
	contains(t, h.expect(exitRuntime, "run"), "nenhuma fonte")
}

// fakeBoards serves a Greenhouse board and the YC directory.
func fakeBoards(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /gh/v1/boards/{token}/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("token") != "acme" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jobs": []map[string]any{
			{"id": 1, "title": "Platform Engineer", "company_name": "Acme", "absolute_url": "https://boards.greenhouse.io/acme/jobs/1",
				"location": map[string]any{"name": "Remote - LATAM"},
				"content":  "<p>Go, Kubernetes, PostgreSQL and Terraform. Contractor role paid in USD. System design interview.</p>"},
			{"id": 2, "title": "Backend Engineer", "company_name": "Acme", "absolute_url": "https://boards.greenhouse.io/acme/jobs/2",
				"location": map[string]any{"name": "Remote"},
				"content":  "<p>Go and AWS. Salary $90,000 - $110,000 per year.</p>"},
		}})
	})
	mux.HandleFunc("GET /yc/api/companies/all.json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{"name": "Acme", "slug": "acme-yc", "website": "https://acme.dev", "isHiring": true}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func workflowConfig(url string) string {
	return fmt.Sprintf(`db_path: cockpit.db
notify:
  telegram:
    token: ""
sources:
  - name: greenhouse
    enabled: true
    every: 6h
    slugs: [acme]
    params: {base_url: %[1]s/gh}
  - name: yc
    enabled: false
    params: {base_url: %[1]s/yc, detect_limit: "3"}
`, url)
}

// TestWorkflow drives every subcommand through a realistic session.
func TestWorkflow(t *testing.T) {
	srv := fakeBoards(t)
	h := newHarness(t, workflowConfig(srv.URL))
	const id = "greenhouse:acme:1"

	out := h.must("collect")
	contains(t, out, "greenhouse", "2 vagas novas")
	contains(t, h.expect(exitUsage, "collect", "nope"), "fonte desconhecida")

	out = h.must("feed")
	contains(t, out, "FIT", "Platform Engineer", id, "verificar local", "https://boards.greenhouse.io/acme/jobs/1")
	// Decisions with no practice logged: readiness never blocks applying.
	contains(t, out, "aplicar agora", "verificar local  Acme")
	if strings.Index(out, "Platform Engineer") > strings.Index(out, "Backend Engineer") {
		t.Error("feed not ordered by fit")
	}
	contains(t, h.must("feed", "-family", "platform", "-limit", "1"), "Platform Engineer")
	if out := h.must("feed", "-min-fit", "100"); !strings.Contains(out, "Feed vazio") {
		t.Errorf("min-fit 100: %s", out)
	}
	contains(t, h.must("feed", "-all"), "FILTRO")

	out = h.must("job", id)
	contains(t, out, "Fit:", "Prontidão por trilha", "maior lacuna", "Kit de aplicação", "Platform Engineer at Acme", "fora do pipeline")

	h.now = h.now.Add(48 * time.Hour)
	contains(t, h.must("app", id, "saved", "-note", "gostei"), "agora está em saved", "applied")
	contains(t, h.expect(exitRuntime, "app", id, "offer"), "invalid transition")
	h.expect(exitRuntime, "app", "nope", "saved")
	h.must("app", id, "applied")
	contains(t, h.must("app", "list"), "applied", "Platform Engineer")
	contains(t, h.must("app", "list", "saved"), "Nenhuma candidatura")
	contains(t, h.must("job", id), "Pipeline: applied", "saved → applied")

	h.now = h.now.Add(8 * 24 * time.Hour)
	contains(t, h.must("followups"), "Platform Engineer, Acme")

	contains(t, h.must("interview", id, "system_design", "live_coding"), "system_design, live_coding")
	h.expect(exitRuntime, "interview", "nope", "system_design")

	contains(t, h.must("log", "live_coding", "two-sum", "-minutes", "12"), "Conta para o progresso", "Próxima revisão: 2026-12-13")
	contains(t, h.must("log", "-minutes", "90", "live_coding", "valid-anagram"), "Não conta")
	contains(t, h.expect(exitUsage, "log", "cooking", "x"), "trilha desconhecida")
	contains(t, h.expect(exitUsage, "log", "live_coding", "nope"), "não existe")

	contains(t, h.must("tracks"), "Live coding", "1/143", "Sequência: 1 dia")
	contains(t, h.must("today"), "Sessão de hoje", "Problema novo", "Inglês")
	contains(t, h.must("gaps"), "vagas salvas ou em processo", "aparece em 100%", "Trilhas que mais seguram")
	contains(t, h.must("bands"), "P50", "100.000")
	contains(t, h.must("bands", "-family", "platform"), "Nenhuma vaga com salário")
	contains(t, h.must("cover", id, "-template", "short", "-why", "you ship infra tools"), "Hi Acme team", "you ship infra tools")
	h.expect(exitRuntime, "cover", "nope", "-why", "x")
	contains(t, h.must("rescore"), "2 vagas")
	contains(t, h.must("renormalize"), "2 vagas renormalizadas", "2 com score recalculado")
	contains(t, h.must("health"), "greenhouse", "sim", "ok", "Fontes saudáveis: 1 de 1")
	contains(t, h.must("metrics"), "aplicadas 1", "tempo mediano até aplicar: 2.0 dias", "fontes saudáveis: 1 de 1")

	// Digest: the jobs were first seen 8 days ago.
	contains(t, h.must("digest"), "0 vagas novas")
	contains(t, h.must("digest", "-since", "300h"), "2 vagas novas elegíveis", "Platform Engineer")
	contains(t, h.must("digest", "-since", "300h", "-html"), "<!DOCTYPE html>")
	n := &fakeNotifier{}
	h.notifier = n
	contains(t, h.must("digest", "-since", "300h", "-send"), "Resumo enviado via fake (2 vagas)")
	// Nothing new, but the pending follow-up is still worth a message.
	contains(t, h.must("digest", "-send"), "Resumo enviado via fake (0 vagas)")
	if len(n.msgs) != 2 || !strings.Contains(n.msgs[0].Text, "Platform Engineer") {
		t.Errorf("messages = %+v", n.msgs)
	}

	contains(t, h.must("discover"), "yc", "Empresas no registro: 1")
	// The board is found on Greenhouse first, so no other ATS is asked.
	contains(t, h.must("company", "Acme Corp", "-slug", "acme"), "já está no cockpit (greenhouse/acme)")
	if code, _, errOut := h.run("company"); code == 0 || !strings.Contains(errOut, "informe o nome da empresa") {
		t.Errorf("company without a name = %d, %q", code, errOut)
	}

	var served string
	h.listen = func(addr string, hd http.Handler) error {
		served = addr
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = addr
		hd.ServeHTTP(rec, req)
		if strings.HasPrefix(addr, "127.") {
			// The example profile is not the person's: the first run asks for it.
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/setup" {
				t.Errorf("GET / = %d to %q, want 303 to /setup", rec.Code, rec.Header().Get("Location"))
			}
			saveProfileVia(t, hd, addr)
			rec = httptest.NewRecorder()
			req = httptest.NewRequest("GET", "/", nil)
			req.Host = addr
			hd.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("GET / after setup = %d", rec.Code)
			}
		}
		// DNS rebinding: a foreign host name pointing at 127.0.0.1 is refused.
		rec = httptest.NewRecorder()
		req = httptest.NewRequest("GET", "/", nil)
		req.Host = "evil.example:8080"
		hd.ServeHTTP(rec, req)
		if strings.HasPrefix(addr, "127.") && rec.Code != http.StatusMisdirectedRequest {
			t.Errorf("foreign host on loopback = %d, want 421", rec.Code)
		}
		return nil
	}
	contains(t, h.must("serve"), "http://127.0.0.1:8080", "abra http://127.0.0.1:8080/setup")
	// The setup page wrote profile.yaml; the CLI now reads it.
	if b, err := os.ReadFile(h.prof); err != nil || !strings.Contains(string(b), "name: Ana Lima") {
		t.Errorf("profile.yaml after setup: %v\n%s", err, b)
	}
	contains(t, h.must("rescore"), "2 vagas")
	if served != "127.0.0.1:8080" {
		t.Errorf("served on %q", served)
	}
	contains(t, h.expect(exitOK, "serve", "-addr", "0.0.0.0:9999"), "não é localhost")
}

func TestRunSchedulerStopsOnCancel(t *testing.T) {
	srv := fakeBoards(t)
	h := newHarness(t, workflowConfig(srv.URL))
	ctx, cancel := context.WithCancel(context.Background())
	h.ctx = ctx
	n := &fakeNotifier{}
	h.notifier = n
	h.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}
	out := h.must("run")
	contains(t, out, "Resumo diário via fake", "coletado: greenhouse (2 novas)", "resumo enviado (2 vagas)", "Agendador parado")
	if len(n.msgs) != 1 {
		t.Errorf("messages = %d", len(n.msgs))
	}
}

func TestParseInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(new(bytes.Buffer))
	b := fs.Bool("b", false, "")
	pos, err := parse(fs, []string{"a", "-b", "c", "--", "-d", "e"})
	if err != nil || !*b || strings.Join(pos, ",") != "a,c,-d,e" {
		t.Errorf("pos=%v b=%v err=%v", pos, *b, err)
	}
}

func TestHelpers(t *testing.T) {
	for in, want := range map[float64]string{0: "0", 999: "999", 1000: "1.000", 1234567.6: "1.234.568", -2500: "-2.500"} {
		if got := money(in); got != want {
			t.Errorf("money(%v) = %q, want %q", in, got, want)
		}
	}
	if bar(0.5) != "[##########..........]" || bar(2) != "["+strings.Repeat("#", 20)+"]" {
		t.Error("bar")
	}
	if oneLine("a\n  b", 0) != "a b" || oneLine("abcdef", 4) != "abc…" {
		t.Error("oneLine")
	}
	if len(sortedKeys(map[string]int{"b": 1, "a": 2})) != 2 {
		t.Error("sortedKeys")
	}
}

// saveProfileVia fills the setup form on a served UI, as a browser would.
func saveProfileVia(t *testing.T, hd http.Handler, host string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/setup", nil)
	req.Host = host
	hd.ServeHTTP(rec, req)
	m := regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`).FindStringSubmatch(rec.Body.String())
	if m == nil {
		t.Fatalf("no csrf token on /setup (%d)", rec.Code)
	}
	form := url.Values{
		"csrf": {m[1]}, "name": {"Ana Lima"}, "years": {"6"}, "current": {"senior"}, "accept": {"senior"},
		"currency": {"USD"}, "contract": {"contractor"}, "family_platform": {"1"},
		"skill_name": {"go"}, "skill_level": {"3"},
	}
	req = httptest.NewRequest("POST", "/setup", strings.NewReader(form.Encode()))
	req.Host = host
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec = httptest.NewRecorder()
	hd.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /setup = %d\n%s", rec.Code, rec.Body)
	}
}
