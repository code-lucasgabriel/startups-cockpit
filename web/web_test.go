package web

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

func TestPagesRender(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		path string
		want []string
	}{
		{"/", []string{"Novas vagas elegíveis", "Platform Engineer", "Acme", "Backend Developer", "US$ 60.000–80.000/ano"}},
		{jobPath(idPlatform), []string{"Platform Engineer", "De onde veio o fit", "Prontidão para o loop", "Kit de aplicação", "Cover letter", "We build infra."}},
		{"/tracks", []string{"Trilhas de preparação", "Sessão de hoje", "Registrar evidência", "System design", "Contains Duplicate", "interviewing.io"}},
		{"/pipeline", []string{"Pipeline", "Funil", "Lacunas", "Taxa de resposta"}},
		{"/close", []string{"Faixas salariais coletadas", "Calculadora", "Checklist de contrato", pipeline.CalculatorDisclaimer}},
		{"/health", []string{"Saúde das fontes", "Elegibilidade do Brasil", "% verificar local"}},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			body := e.mustGet(c.path)
			mustContain(t, body, c.want...)
			mustContain(t, body, `<link rel="stylesheet" href="/static/style.css">`)
		})
	}
}

func TestStaticCSS(t *testing.T) {
	e := newEnv(t)
	rec := e.do(httptest.NewRequest(http.MethodGet, "/static/style.css", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("css = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("content type %q", ct)
	}
	mustContain(t, rec.Body.String(), "color-scheme: dark", ".gauge", ".lamp.alert")
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/", jobPath(idPlatform), "/nope"} {
		rec := e.do(httptest.NewRequest(http.MethodGet, path, nil))
		h := rec.Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "frame-ancestors 'none'", "style-src 'self'", "form-action 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", path, csp, want)
			}
		}
		if strings.Contains(csp, "http") {
			t.Errorf("%s: CSP allows an external source: %q", path, csp)
		}
		if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
		if got := h.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q", path, got)
		}
	}
}

func TestNotFound(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/jobs/nope", "/nope", "/jobs/" + url.PathEscape("x/y")} {
		if code, body := e.get(path); code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, code)
		} else {
			mustContain(t, body, "404")
		}
	}
	for _, path := range []string{"/jobs/nope/state", "/jobs/nope/notes", "/jobs/nope/interview"} {
		if rec := e.post(path, url.Values{"to": {"saved"}}); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rec.Code)
		}
	}
}

// feedOrder returns the job titles in the order the feed shows them.
func feedOrder(body string, titles ...string) []string {
	type pos struct {
		title string
		at    int
	}
	var ps []pos
	for _, ti := range titles {
		if i := strings.Index(body, ">"+html.EscapeString(ti)+"</a>"); i >= 0 {
			ps = append(ps, pos{ti, i})
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].at < ps[j].at })
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.title
	}
	return out
}

func TestFeedOrderedByFit(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/")
	var shown []model.Job
	for _, id := range []string{idPlatform, idBackend, idEvil, idSlash} {
		shown = append(shown, e.jobs[id])
	}
	sort.SliceStable(shown, func(i, j int) bool {
		fi, fj := e.score(shown[i].ID).Fit, e.score(shown[j].ID).Fit
		if fi != fj {
			return fi > fj
		}
		return shown[i].FirstSeen.After(shown[j].FirstSeen)
	})
	var titles, want []string
	for _, j := range shown {
		titles = append(titles, j.Title)
		want = append(want, j.Title)
	}
	got := feedOrder(body, titles...)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("feed order = %v, want %v", got, want)
	}
	// Not eligible: filtered out by default. Unscored: not in the feed.
	mustNotContain(t, body, "Infra Engineer", "Data Engineer")
	// Fit, readiness and decision label of the top job.
	top := e.score(shown[0].ID)
	mustContain(t, body, fmt.Sprintf(`<strong class="num">%d</strong>`, top.Fit))
	// The page shows the decision stored by the scorer: both come from
	// score.Decide, from fit and filters, with no practice logged.
	if want := score.Decide(top, profile.DecisionThresholds{}); top.Decision != want || want == score.DecisionIgnore {
		t.Errorf("top decision stored %q, want %q (not ignore)", top.Decision, want)
	}
	mustContain(t, body, `class="decision `+"d-"+strings.ReplaceAll(top.Decision, "_", "-")+`">`+score.DecisionLabel(top.Decision)+"</span>")
}

func TestFeedFilters(t *testing.T) {
	e := newEnv(t)
	platformFit := e.score(idPlatform).Fit
	backendFit := e.score(idBackend).Fit
	if platformFit <= backendFit {
		t.Fatalf("fixture: platform fit %d should beat backend fit %d", platformFit, backendFit)
	}

	body := e.mustGet("/?min_fit=" + strconv.Itoa(backendFit+1))
	mustContain(t, body, "Platform Engineer")
	mustNotContain(t, body, "Backend Developer")

	body = e.mustGet("/?family=backend")
	mustContain(t, body, "Backend Developer", `<option value="backend" selected>`)
	mustNotContain(t, body, "Platform Engineer")

	body = e.mustGet("/?filtered=1")
	mustContain(t, body, "Infra Engineer", "eligibility: vaga não elegível do Brasil", `class="row filtered"`)

	body = e.mustGet("/?days=5")
	mustContain(t, body, "Platform Engineer")
	mustNotContain(t, body, "Backend Developer")

	// Dismissed jobs leave the feed unless asked for.
	if rec := e.post(jobPath(idBackend)+"/state", url.Values{"to": {"dismissed"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("dismiss = %d", rec.Code)
	}
	mustNotContain(t, e.mustGet("/"), "Backend Developer")
	body = e.mustGet("/?dismissed=1")
	mustContain(t, body, "Backend Developer", "Descartada")
}

func TestFeedInvalidFilter(t *testing.T) {
	e := newEnv(t)
	code, body := e.get("/?min_fit=abc&days=-1")
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("code = %d, want 422", code)
	}
	mustContain(t, body, "Fit mínimo deve ser um número de 0 a 100.", "Novas desde")
	// The invalid filters are ignored, not applied.
	mustContain(t, body, "Platform Engineer", "Backend Developer")
}

func TestFeedVerifyLocationBadge(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/")
	mustContain(t, body,
		`<span class="badge warn" title="Nenhuma evidência de elegibilidade encontrada no anúncio.">verificar local</span>`,
		`<span class="badge ok" title="Remote - Brazil">elegível do Brasil</span>`,
	)
	// The unknown job is shown, never hidden.
	mustContain(t, body, "Backend Developer")
	detail := e.mustGet(jobPath(idBackend))
	mustContain(t, detail, "verificar local", "confirme com a empresa se contrata do Brasil")
}

func TestFeedQuickActions(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/?family=platform")
	mustContain(t, body, `action="/jobs/greenhouse:acme:1/state"`, `value="saved"`, `value="dismissed"`,
		`name="back" value="/?family=platform"`)

	rec := e.post(jobPath(idPlatform)+"/state", url.Values{"to": {"saved"}, "back": {"/?family=platform"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?family=platform" {
		t.Fatalf("save = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if a, _ := e.app(idPlatform); a.State != model.StateSaved {
		t.Errorf("state = %q, want saved", a.State)
	}
	body = e.mustGet("/?family=platform")
	mustContain(t, body, `<span class="badge state">Salva</span>`)
	// Saved jobs cannot be saved again.
	mustNotContain(t, body, `<input type="hidden" name="to" value="saved">`)
}

func TestRedirectBackMustBeLocal(t *testing.T) {
	for _, back := range []string{"//evil.example/x", "https://evil.example/", "/\\evil.example", "javascript:alert(1)"} {
		e := newEnv(t)
		rec := e.post(jobPath(idPlatform)+"/state", url.Values{"to": {"saved"}, "back": {back}})
		if loc := rec.Header().Get("Location"); loc != jobPath(idPlatform)+"?ok=state" {
			t.Errorf("back %q redirected to %q", back, loc)
		}
	}
}

func TestJobDetailBreakdown(t *testing.T) {
	e := newEnv(t)
	sc := e.score(idPlatform)
	body := e.mustGet(jobPath(idPlatform))
	if len(sc.Breakdown.Components) != 5 {
		t.Fatalf("components = %d", len(sc.Breakdown.Components))
	}
	for _, c := range sc.Breakdown.Components {
		head := fmt.Sprintf(`<tr><td>%s</td><td class="num">%s</td><td class="tape-col"><svg class="tape %s"`,
			componentLabel(c.Name), fmtDec(c.Value, 2), level(int(100*clamp01(c.Value)+0.5)))
		tail := fmt.Sprintf(`<td class="num">%s</td><td class="num">%s</td><td>%s</td></tr>`,
			fmtPct(c.Weight), fmtDec(100*c.Weighted, 1), html.EscapeString(c.Detail))
		mustContain(t, body, head, tail)
	}
	mustContain(t, body,
		fmt.Sprintf(`aria-label="FIT: %d de 100"`, sc.Fit),
		html.EscapeString(sc.Breakdown.Summary),
		`<span class="chip ok">go</span>`,
		`<span class="chip warn">terraform</span>`,
		"Pontuada em 02/12/2026",
	)
	// Readiness is computed live; with no evidence the biggest gap is the
	// heaviest loop track of the junior row (live coding, 45%).
	mustContain(t, body, "Antes da entrevista, estude live coding: é sua maior lacuna para esta vaga (45% do loop).", `<tr class="gap">`)
	if got := readinessOn(t, body); got != "0" {
		t.Errorf("readiness = %s, want 0", got)
	}
	// Salary band from the stored jobs, application kit, original link.
	mustContain(t, body, "US$ 70.000", "Platform Engineer at Acme", "linkedin: https://www.linkedin.com/in/seu-perfil",
		`href="https://boards.greenhouse.io/acme/jobs/1" target="_blank" rel="noopener noreferrer"`)
	// Description is plain text with line breaks kept by CSS.
	mustContain(t, body, `<div class="desc">We build infra.`+"\n"+`You will run Kubernetes.</div>`)
}

func TestJobDetailFailsAndUnscored(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet(jobPath(idUSOnly))
	mustContain(t, body, "Filtros duros que falharam", "eligibility: vaga não elegível do Brasil",
		"Must be located in the US", score.DecisionLabel(score.DecisionIgnore))

	body = e.mustGet(jobPath(idUnscored))
	mustContain(t, body, "o fit abaixo foi calculado agora", "Data Engineer")
}

func TestJobIDWithSlash(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/?family=devtools")
	mustContain(t, body, `href="/jobs/github:acme:acme%2Fjobs%2312"`)
	mustContain(t, e.mustGet(jobPath(idSlash)), "Go Developer")
	rec := e.post(jobPath(idSlash)+"/state", url.Values{"to": {"saved"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST = %d", rec.Code)
	}
	if a, _ := e.app(idSlash); a.State != model.StateSaved {
		t.Errorf("state = %q", a.State)
	}
}

func TestStateTransitions(t *testing.T) {
	e := newEnv(t)
	path := jobPath(idPlatform) + "/state"
	rec := e.post(path, url.Values{"to": {"saved"}, "note": {"parece boa"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d\n%s", rec.Code, rec.Body)
	}
	if loc := rec.Header().Get("Location"); loc != jobPath(idPlatform)+"?ok=state" {
		t.Errorf("location = %q", loc)
	}
	a, ok := e.app(idPlatform)
	if !ok || a.State != model.StateSaved || len(a.History) != 2 || a.History[1].Note != "parece boa" {
		t.Fatalf("app = %+v", a)
	}
	body := e.mustGet(jobPath(idPlatform) + "?ok=state")
	mustContain(t, body, "Estado atualizado.", "parece boa", `value="applied"`, `value="dismissed"`)
	mustNotContain(t, body, `name="to" value="offer"`)

	// Not an edge of the diagram: error inline, state unchanged.
	rec = e.post(path, url.Values{"to": {"offer"}, "note": {"pulando etapas"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "Transição inválida: Salva → Oferta.", `value="pulando etapas"`)
	if a, _ := e.app(idPlatform); a.State != model.StateSaved || len(a.History) != 2 {
		t.Errorf("state changed: %+v", a)
	}

	rec = e.post(path, url.Values{"to": {"hired"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "Estado desconhecido")

	rec = e.post(path, url.Values{"to": {"applied"}, "note": {strings.Repeat("x", maxNoteLen+1)}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("long note = %d", rec.Code)
	}
	if a, _ := e.app(idPlatform); a.State != model.StateSaved {
		t.Errorf("state changed on a long note: %q", a.State)
	}

	// Walk to a terminal state: no more buttons.
	for _, to := range []string{"applied", "rejected"} {
		if rec := e.post(path, url.Values{"to": {to}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s = %d", to, rec.Code)
		}
	}
	mustContain(t, e.mustGet(jobPath(idPlatform)), "Estado final")
}

func TestCSRF(t *testing.T) {
	e := newEnv(t)
	path := jobPath(idPlatform) + "/state"
	cases := []struct {
		name    string
		form    url.Values
		headers []string
	}{
		{"foreign origin", url.Values{"to": {"saved"}}, []string{"Origin", "http://evil.example", "Sec-Fetch-Site", ""}},
		{"cross-site fetch", url.Values{"to": {"saved"}}, []string{"Sec-Fetch-Site", "cross-site"}},
		{"missing token", url.Values{"to": {"saved"}, csrfField: {""}}, nil},
		{"wrong token", url.Values{"to": {"saved"}, csrfField: {"deadbeef"}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := e.post(path, c.form, c.headers...)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("code = %d, want 403", rec.Code)
			}
			if _, ok := e.app(idPlatform); ok {
				t.Error("application was created")
			}
		})
	}
	// A non-browser client with the token and no Origin is fine.
	form := url.Values{"to": {"saved"}, csrfField: {e.token}}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := e.do(req); rec.Code != http.StatusSeeOther {
		t.Errorf("same-origin without headers = %d", rec.Code)
	}
}

func TestHTMLEscaping(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/", jobPath(idEvil)} {
		body := e.mustGet(path)
		mustNotContain(t, body, "<script", "<b>Evil</b>", "<img src=x", `href="javascript`)
		mustContain(t, body, "&lt;script&gt;alert(&#34;title&#34;)&lt;/script&gt; Engineer", "&lt;b&gt;Evil&lt;/b&gt; Corp")
	}
	body := e.mustGet(jobPath(idEvil))
	mustContain(t, body, `&lt;script&gt;alert(&#34;desc&#34;)&lt;/script&gt;`, "&lt;img src=x onerror=alert(1)&gt;", `href="#ZgotmplZ"`)
}

func TestNotes(t *testing.T) {
	e := newEnv(t)
	rec := e.post(jobPath(idBackend)+"/notes", url.Values{"notes": {"falar com <recruiter>"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("notes = %d", rec.Code)
	}
	a, ok := e.app(idBackend)
	if !ok || a.Notes != "falar com <recruiter>" || a.State != model.StateNew {
		t.Fatalf("app = %+v", a)
	}
	mustContain(t, e.mustGet(jobPath(idBackend)+"?ok=notes"), "Notas salvas.", "falar com &lt;recruiter&gt;")

	long := strings.Repeat("y", maxNotesLen+1)
	rec = e.post(jobPath(idBackend)+"/notes", url.Values{"notes": {long}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("long notes = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "As notas devem ter no máximo", long)
	if a, _ := e.app(idBackend); a.Notes != "falar com <recruiter>" {
		t.Errorf("notes changed: %q", a.Notes)
	}
}

func TestInterviewLogMovesCompanyWeights(t *testing.T) {
	e := newEnv(t)
	path := jobPath(idPlatform) + "/interview"
	rec := e.post(path, url.Values{"track": {"system_design"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("before applying = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "antes de registrar entrevistas")

	for _, to := range []string{"saved", "applied"} {
		if rec := e.post(jobPath(idPlatform)+"/state", url.Values{"to": {to}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s = %d", to, rec.Code)
		}
	}
	for _, bad := range []url.Values{{}, {"track": {"cooking"}}} {
		if rec := e.post(path, bad); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v = %d, want 422", bad, rec.Code)
		}
	}
	rec = e.post(path, url.Values{"track": {"system_design", "live_coding"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("interview = %d\n%s", rec.Code, rec.Body)
	}
	a, _ := e.app(idPlatform)
	if strings.Join(a.InterviewLog, ",") != "system_design,live_coding" {
		t.Errorf("log = %v", a.InterviewLog)
	}
	body := e.mustGet(jobPath(idPlatform) + "?ok=interview")
	mustContain(t, body, "Entrevista registrada.", "Pesos vindos do que Acme cobrou", "System design × 1",
		"Antes da entrevista, estude live coding: é sua maior lacuna para esta vaga (50% do loop).")
	// Other jobs of the same company use the same weights.
	mustContain(t, e.mustGet(jobPath(idSlash)), "Pesos vindos do que Acme cobrou")
}

func TestEvidenceRecomputesReadiness(t *testing.T) {
	e := newEnv(t)
	before := readinessOn(t, e.mustGet(jobPath(idPlatform)))

	rec := e.post("/evidence", url.Values{
		"track": {"system_design"}, "item": {"url-shortener"},
		"minutes": {"40"}, "self_score": {"4"}, "link": {"https://example.com/design"}, "note": {"rubrica ok"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("evidence = %d\n%s", rec.Code, rec.Body)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/tracks?logged=") {
		t.Fatalf("location = %q", loc)
	}
	ev, err := e.st.ListEvidence("system_design")
	if err != nil || len(ev) != 1 {
		t.Fatalf("evidence = %v, %v", ev, err)
	}
	if want := testNow.AddDate(0, 0, 1); !ev[0].NextReview.Equal(want) {
		t.Errorf("stored next review = %v, want %v", ev[0].NextReview, want)
	}
	body := e.mustGet(stripFragment(loc))
	mustContain(t, body, "System design: Encurtador de URL", "Contou para o progresso.", "Próxima revisão em 03/12/2026.")

	after := readinessOn(t, e.mustGet(jobPath(idPlatform)))
	progress := tracks.AllProgress(e.trk, ev, testNow)
	want, _ := score.Readiness(e.jobs[idPlatform], progress, nil)
	if after != strconv.Itoa(want) || after == before {
		t.Errorf("readiness before %s after %s, want %d", before, after, want)
	}
	// The feed uses live readiness too.
	mustContain(t, e.mustGet("/?family=platform"), fmt.Sprintf(`<span class="num">%d</span>`, want))
}

func TestEvidenceThatDoesNotCount(t *testing.T) {
	e := newEnv(t)
	rec := e.post("/evidence", url.Values{"track": {"live_coding"}, "item": {"contains-duplicate"}, "minutes": {"90"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("evidence = %d", rec.Code)
	}
	body := e.mustGet(stripFragment(rec.Header().Get("Location")))
	mustContain(t, body, "Live coding: Contains Duplicate", "<strong>não contou</strong>", "Resolvido dentro do tempo-alvo")
	ev, _ := e.st.ListEvidence("live_coding")
	if len(ev) != 1 || !ev[0].NextReview.IsZero() {
		t.Errorf("evidence = %+v", ev)
	}
}

func TestEvidenceValidation(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		form url.Values
		want string
	}{
		{url.Values{}, "Escolha a trilha."},
		{url.Values{"track": {"cooking"}, "item": {"x"}}, "Trilha desconhecida."},
		{url.Values{"track": {"system_design"}}, "Informe o item."},
		{url.Values{"track": {"system_design"}, "item": {"nope"}}, "não existe na trilha"},
		{url.Values{"track": {"system_design"}, "item": {"chat"}, "minutes": {"-3"}}, "Minutos deve ser"},
		{url.Values{"track": {"system_design"}, "item": {"chat"}, "self_score": {"9"}}, "A autoavaliação vai de 1 a 5."},
		{url.Values{"track": {"star"}, "item": {"x"}, "link": {"javascript:alert(1)"}}, "O link deve ser uma URL http(s) completa."},
		{url.Values{"track": {"system_design"}, "item": {"chat"}, "note": {strings.Repeat("n", maxNotesLen+1)}}, "A nota deve ter no máximo"},
	}
	for _, c := range cases {
		rec := e.post("/evidence", c.form)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v = %d, want 422", c.form, rec.Code)
			continue
		}
		mustContain(t, rec.Body.String(), c.want, "Corrija os campos marcados.")
	}
	if ev, _ := e.st.ListEvidence(""); len(ev) != 0 {
		t.Errorf("stored %d evidence on invalid input", len(ev))
	}
	// The typed input survives the error.
	rec := e.post("/evidence", url.Values{"track": {"system_design"}, "item": {"chat"}, "self_score": {"9"}, "link": {"https://x.example/a"}})
	mustContain(t, rec.Body.String(), `value="https://x.example/a"`, `<option value="system_design" selected>`)
}

func TestTracksPage(t *testing.T) {
	e := newEnv(t)
	// A design solved 5 days ago is overdue for its 1-day review; English
	// done yesterday and today makes a 2-day streak.
	for _, ev := range []model.Evidence{
		{TrackID: "system_design", ItemID: "rate-limiter", At: days(5), Minutes: 40, SelfScore: 4},
		{TrackID: "english", ItemID: "daily-session", At: days(1), Minutes: 20, SelfScore: 3},
		{TrackID: "english", ItemID: "daily-session", At: testNow.Add(-time.Hour), Minutes: 15, SelfScore: 4},
		{TrackID: "live_coding", ItemID: "contains-duplicate", At: days(0), Minutes: 10},
	} {
		if _, err := e.st.AddEvidence(ev); err != nil {
			t.Fatal(err)
		}
	}
	body := e.mustGet("/tracks?track=system_design&item=chat")
	mustContain(t, body,
		"Rate limiter", "revisão atrasada", "28/11/2026", "4 dia(s)", // due 28/11, 4 days late
		`<span class="big">2</span> / 30 dias de inglês`,
		"Problema novo: <a href=\"https://leetcode.com/problems/valid-anagram/\"",
		`<option value="system_design" selected>`, `value="chat"`,
		"Honesto sobre limites", "mocks com pessoas",
		`<span class="badge ok">feito</span>`,
	)
}

func TestPipelinePage(t *testing.T) {
	e := newEnv(t)
	old := days(10)
	apps := []model.Application{
		{JobID: idPlatform, State: model.StateApplied, History: []model.Transition{
			{To: model.StateNew, At: days(12)}, {From: model.StateNew, To: model.StateSaved, At: days(11)},
			{From: model.StateSaved, To: model.StateApplied, At: old}}},
		{JobID: idBackend, State: model.StateSaved, History: []model.Transition{
			{To: model.StateNew, At: days(3)}, {From: model.StateNew, To: model.StateSaved, At: days(2)}}},
		{JobID: idSlash, State: model.StateRejected, History: []model.Transition{
			{To: model.StateNew, At: days(9)}, {From: model.StateNew, To: model.StateSaved, At: days(9)},
			{From: model.StateSaved, To: model.StateApplied, At: days(8)}, {From: model.StateApplied, To: model.StateRejected, At: days(7)}}},
		{JobID: idEvil, State: model.StateDismissed, History: []model.Transition{{To: model.StateNew, At: days(3)}, {From: model.StateNew, To: model.StateDismissed, At: days(3)}}},
	}
	for _, a := range apps {
		if err := e.st.SaveApplication(a, testNow); err != nil {
			t.Fatal(err)
		}
	}
	body := e.mustGet("/pipeline")
	mustContain(t, body,
		"Salvas", "Aplicadas", "Encerradas", "Platform Engineer", "Backend Developer", "Go Developer",
		"Vaga aplicada há 10 dias sem resposta.",
		"1 vaga(s) descartada(s) fora do quadro.",
		// kubernetes is required by both saved/applied jobs; level 2.
		"<strong>kubernetes</strong> aparece em 100% e você está em nível 2.",
		"<strong>rust</strong> aparece em 50% e você está em nível 0.",
		"Skills exigidas nas 2 vaga(s)",
	)
	f := pipeline.ComputeFunnel(apps)
	mustContain(t, body, fmt.Sprintf(`<tr><th>Aplicadas</th><td class="num">%d</td></tr>`, f.Applied))
	mustNotContain(t, body, "<h2>Novas")
}

func TestClosePage(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/close?usd_month=3000&brl_month=10.000&clt_brl_month=12000,50")
	mustContain(t, body,
		"US$ 70.000", "US$ 100.000", // band midpoints
		"R$ 15.000,00/mês", "US$ 2.000,00/mês",
		"Diferença anual bruta", "CLT anual bruto = mensal × 13,33",
		pipeline.CalculatorDisclaimer, pipeline.ContractChecklistNote, "Propriedade intelectual",
	)
	code, body := e.get("/close?usd_month=abc&clt_brl_month=5000")
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid = %d", code)
	}
	mustContain(t, body, "Valor inválido.")
	code, body = e.get("/close?clt_brl_month=5000")
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("clt only = %d", code)
	}
	mustContain(t, body, "informe também o valor contractor")
}

func TestCoverLetter(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet(jobPath(idPlatform) + "?cover=short&why=" + url.QueryEscape("you build <infra> I use"))
	mustContain(t, body, "Hi Acme team,", "go, kubernetes and terraform", "you build &lt;infra&gt; I use",
		`<option value="short" selected>`)
	mustContain(t, e.mustGet(jobPath(idPlatform)+"?cover=impact&why="), "Escreva por que esta empresa")
	mustContain(t, e.mustGet(jobPath(idPlatform)+"?cover=bogus&why=x"), "Modelo de carta desconhecido.")
	mustContain(t, e.mustGet(jobPath(idPlatform)+"?cover=short&why="+strings.Repeat("w", maxWhyLen+1)), "no máximo")
	// No matching skills: the error from the renderer is shown.
	mustContain(t, e.mustGet(jobPath(idUnscored)+"?cover=short&why=x"), "Não foi possível montar a carta")
}

func TestHealthPage(t *testing.T) {
	e := newEnv(t)
	runs := []struct {
		src   string
		found int
		err   error
	}{
		{"greenhouse", 12, nil},
		{"lever", 0, nil},
		{"lever", 0, nil},
		{"hn", 0, fmt.Errorf("http 503 <boom>")},
	}
	for i, r := range runs {
		at := testNow.Add(time.Duration(i-10) * time.Hour)
		id, err := e.st.StartRun(r.src, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.st.FinishRun(id, at.Add(time.Minute), r.found, r.err); err != nil {
			t.Fatal(err)
		}
	}
	cfg := e.cfg
	cfg.Sources = []profile.Source{{Name: "ashby", Enabled: true}, {Name: "gupy", Enabled: false}, {Name: "greenhouse", Enabled: true}}
	h, err := New(Deps{Store: e.st, Profile: e.prof, Tracks: e.trk, Now: func() time.Time { return testNow }, Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	body := rec.Body.String()
	mustContain(t, body, "greenhouse", "saudável", "lever", "0 vagas", `<td class="num">2</td>`,
		"http 503 &lt;boom&gt;", "Habilitadas no config e nunca executadas: ashby.")
	mustNotContain(t, body, "gupy")
	// 6 jobs: 3 yes, 1 no, 2 unknown → 33% unknown.
	mustContain(t, body, `<td class="num">2</td><td class="num">6</td><td class="num"><strong>33%</strong>`)
}

func TestNewDefaults(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Error("New without a store should fail")
	}
	e := newEnv(t)
	h, err := New(Deps{Store: e.st})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/tracks", "/pipeline", "/close", "/health", jobPath(idPlatform)} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
}

func TestBodyTooLarge(t *testing.T) {
	e := newEnv(t)
	rec := e.post(jobPath(idPlatform)+"/notes", url.Values{"notes": {strings.Repeat("z", maxFormBytes+10)}})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("code = %d, want 400", rec.Code)
	}
}

func TestEmptyStore(t *testing.T) {
	e := newEnv(t)
	st, err := store.Open(t.TempDir() + "/empty.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h, err := New(Deps{Store: st, Profile: e.prof, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/":         "Nenhuma vaga com esses filtros",
		"/pipeline": "Salve vagas para ver",
		"/close":    "Nenhuma vaga coletada informa salário",
		"/health":   "Nenhuma coleta registrada ainda.",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d", path, rec.Code)
		}
		mustContain(t, rec.Body.String(), want)
	}
}

// stripFragment drops "#..." from a redirect target, as a browser does
// before requesting it.
func stripFragment(loc string) string {
	path, _, _ := strings.Cut(loc, "#")
	return path
}
