package web

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// newLearnEnv is a setup env whose profile is filled in (the example, with
// a real name), so the profile page shows the learned panel.
func newLearnEnv(t *testing.T) (*env, string, *[]*profile.Profile) {
	t.Helper()
	p, err := profile.LoadProfile("../config/profile.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Ana Lima"
	return newSetupEnv(t, p)
}

func (e *env) dismiss(id, reason, back string) *http.Response {
	e.t.Helper()
	f := url.Values{"to": {"dismissed"}, "reason": {reason}}
	if back != "" {
		f.Set("back", back)
	}
	return e.post(jobPath(id)+"/state", f).Result()
}

func (e *env) dismissals() []model.Dismissal {
	e.t.Helper()
	ds, err := e.st.ListDismissals()
	if err != nil {
		e.t.Fatal(err)
	}
	return ds
}

func TestFeedOffersDismissReasons(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet("/?family=backend")
	mustContain(t, body, `<details class="dismiss">`, "<summary>Descartar</summary>",
		`action="/jobs/lever:globex:2/state"`, `name="to" value="dismissed"`, `name="back" value="/?family=backend"`,
		`name="csrf" value="`+e.token+`"`,
		`name="reason" value="area"`, "não é minha área", `name="reason" value="too_senior"`, "sênior demais",
		"júnior demais", "empresa não me interessa", "stack que não quero", "salário baixo", "local/fuso", "outro")
}

func TestDismissWithReasonFromFeed(t *testing.T) {
	e := newEnv(t)
	res := e.dismiss(idBackend, model.ReasonStack, "/?family=backend")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/?family=backend&ok=dismissed" {
		t.Fatalf("dismiss = %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	a, ok := e.app(idBackend)
	if !ok || a.State != model.StateDismissed || a.History[len(a.History)-1].Note != "motivo: stack que não quero" {
		t.Fatalf("app = %+v", a)
	}
	ds := e.dismissals()
	if len(ds) != 1 || ds[0].Reason != model.ReasonStack || ds[0].Family != model.FamilyBackend ||
		ds[0].Seniority != model.SeniorityMid || !slices.Equal(ds[0].Skills, []string{"python", "kafka", "rust", "kubernetes"}) ||
		ds[0].CompanyID != "globex" || !ds[0].At.Equal(testNow) {
		t.Fatalf("dismissal = %+v", ds[0])
	}
	body := e.mustGet("/?family=backend&ok=dismissed")
	mustContain(t, body, "Vaga descartada. O motivo fica registrado")
	mustNotContain(t, body, "Backend Developer")
}

func TestDismissFromJobPage(t *testing.T) {
	e := newEnv(t)
	body := e.mustGet(jobPath(idSlash))
	mustContain(t, body, `<details class="dismiss">`, `name="reason" value="other"`, `value="saved"`)
	mustNotContain(t, body, `name="to" value="dismissed">→`)
	res := e.dismiss(idSlash, model.ReasonOther, "")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != jobPath(idSlash)+"?ok=dismissed" {
		t.Fatalf("dismiss = %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	body = e.mustGet(jobPath(idSlash) + "?ok=dismissed")
	mustContain(t, body, "Vaga descartada", "motivo: outro", "Estado final")
	mustNotContain(t, body, `<details class="dismiss">`)
}

func TestDismissBadReason(t *testing.T) {
	e := newEnv(t)
	for _, f := range []url.Values{
		{"to": {"dismissed"}, "reason": {"bogus"}},
		{"to": {"saved"}, "reason": {model.ReasonArea}},
	} {
		rec := e.post(jobPath(idBackend)+"/state", f)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v = %d, want 422", f, rec.Code)
		}
		mustContain(t, rec.Body.String(), "Motivo de descarte inválido.")
	}
	if _, ok := e.app(idBackend); ok {
		t.Error("an invalid reason must not change the state")
	}
	if len(e.dismissals()) != 0 {
		t.Error("an invalid reason must not be stored")
	}
	// No token, no dismissal.
	rec := e.post(jobPath(idBackend)+"/state", url.Values{"to": {"dismissed"}, "reason": {"area"}, "csrf": {"x"}})
	if rec.Code != http.StatusForbidden || len(e.dismissals()) != 0 {
		t.Errorf("without csrf = %d", rec.Code)
	}
	// Dismissing without a reason still works, and records nothing to learn.
	if rec := e.post(jobPath(idBackend)+"/state", url.Values{"to": {"dismissed"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("plain dismiss = %d", rec.Code)
	}
	if len(e.dismissals()) != 0 {
		t.Error("a dismissal without reason has nothing to store")
	}
}

func TestDismissCompanyMutesAndUndo(t *testing.T) {
	e, _, saved := newLearnEnv(t)
	// Acme has two jobs: dismissing one as "empresa" hides both.
	mustContain(t, e.mustGet("/"), "Go Developer")
	res := e.dismiss(idPlatform, model.ReasonCompany, "/")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/?ok=muted" {
		t.Fatalf("dismiss = %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	body := e.mustGet("/?ok=muted")
	mustContain(t, body, "empresa silenciada")
	mustNotContain(t, body, "Go Developer", "Platform Engineer")
	mustContain(t, e.mustGet("/?dismissed=1"), "Go Developer")

	body = e.mustGet("/setup")
	mustContain(t, body, "Aprendido com seus descartes", "Empresas silenciadas", "<strong>Acme</strong>",
		`action="/setup/learn/unmute"`, `name="key" value="acme"`, "Desfazer", "empresa não me interessa × 1")

	rec := e.post("/setup/learn/unmute", url.Values{"key": {"acme"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/setup?ok=unmuted#aprendido" {
		t.Fatalf("unmute = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	mustContain(t, e.mustGet("/"), "Go Developer")
	body = e.mustGet("/setup?ok=unmuted")
	mustContain(t, body, "Empresa de volta ao feed.")
	mustNotContain(t, body, "Empresas silenciadas")
	if rec := e.post("/setup/learn/unmute", url.Values{"key": {"acme"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unmute twice = %d, want 422", rec.Code)
	}
	if len(*saved) != 0 {
		t.Error("muting must not touch the profile")
	}
}

func TestSeniorityDismissalsSuggestAndApply(t *testing.T) {
	e, path, saved := newLearnEnv(t)
	mustContain(t, e.mustGet("/setup"), "Ainda não há descartes com motivo")

	e.dismiss(idPlatform, model.ReasonTooJunior, "")
	body := e.mustGet("/setup")
	mustContain(t, body, "Nenhuma sugestão por enquanto")
	mustNotContain(t, body, "Deixar de aceitar")

	e.dismiss(idEvil, model.ReasonTooJunior, "")
	body = e.mustGet("/setup")
	mustContain(t, body, "Deixar de aceitar vagas júnior", "2 vagas descartadas de nível júnior como &#34;júnior demais&#34;",
		`action="/setup/learn/apply"`, `name="id" value="seniority:junior"`, "Aplicar", "Ignorar")

	rec := e.post("/setup/learn/apply", url.Values{"id": {"seniority:junior"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/setup?ok=learned#aprendido" {
		t.Fatalf("apply = %d to %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if len(*saved) != 1 {
		t.Fatalf("OnProfileSaved called %d times, want 1", len(*saved))
	}
	p, err := profile.LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Seniority.Accept, []model.Seniority{model.SeniorityMid}) || p.Name != "Ana Lima" ||
		p.Skills["go"].Level != 3 {
		t.Errorf("saved profile = %+v", p)
	}
	body = e.mustGet("/setup?ok=learned")
	mustContain(t, body, "Sugestão aplicada ao perfil.")
	mustNotContain(t, body, "Deixar de aceitar vagas júnior")

	// Applying again, or an unknown suggestion, is a 422.
	for _, id := range []string{"seniority:junior", "bogus"} {
		if rec := e.post("/setup/learn/apply", url.Values{"id": {id}}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("apply %q = %d, want 422", id, rec.Code)
		}
	}
	if len(*saved) != 1 {
		t.Error("a refused suggestion must not save")
	}
}

func TestStackDismissalSuggestsAvoidSkills(t *testing.T) {
	e, path, saved := newLearnEnv(t)
	e.dismiss(idBackend, model.ReasonStack, "")
	body := e.mustGet("/setup")
	// python is a strong skill of the profile; kubernetes is past the top 3.
	mustContain(t, body, "Evitar a skill kafka", "Evitar a skill rust", "Pedida em 1 vaga descartada como &#34;stack que não quero&#34;")
	mustNotContain(t, body, "Evitar a skill python", "Evitar a skill kubernetes")

	if rec := e.post("/setup/learn/ignore", url.Values{"id": {"avoid:kafka"}}); rec.Code != http.StatusSeeOther ||
		rec.Header().Get("Location") != "/setup?ok=ignored#aprendido" {
		t.Fatalf("ignore = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	body = e.mustGet("/setup?ok=ignored")
	mustContain(t, body, "Sugestão ignorada.", "Evitar a skill rust")
	mustNotContain(t, body, "Evitar a skill kafka")
	if rec := e.post("/setup/learn/ignore", url.Values{"id": {""}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("ignore empty = %d, want 422", rec.Code)
	}

	if rec := e.post("/setup/learn/apply", url.Values{"id": {"avoid:rust"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("apply = %d\n%s", rec.Code, rec.Body)
	}
	p, err := profile.LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.AvoidSkills, []string{"rust"}) || len(*saved) != 1 {
		t.Fatalf("avoid = %v, saves = %d", p.AvoidSkills, len(*saved))
	}
	// The form shows it, so it can be undone by hand.
	mustContain(t, e.mustGet("/setup"), `name="avoid" value="rust"`)
}

func TestSaveProfileKeepsAvoidSkills(t *testing.T) {
	e, path, _ := newSetupEnv(t, nil)
	f := validProfileForm()
	f.Set("avoid", "Java, php ,java")
	if rec := e.post("/setup", f); rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d\n%s", rec.Code, rec.Body)
	}
	p, err := profile.LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.AvoidSkills, []string{"java", "php"}) {
		t.Errorf("avoid = %v", p.AvoidSkills)
	}
}

func TestApplySuggestionWithoutProfilePath(t *testing.T) {
	e := newEnv(t)
	rec := e.post("/setup/learn/apply", url.Values{"id": {"avoid:rust"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("apply without ProfilePath = %d, want 422", rec.Code)
	}
}
