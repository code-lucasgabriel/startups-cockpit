package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

const setupCV = `Ana Lima
Senior Platform Engineer
github.com/analima

Acme — Platform Engineer, 2018 – present
- Go services on Kubernetes
- Terraform and Go tooling
- Go and Kubernetes operators`

// newSetupEnv is an env whose server can write a profile, starting from the
// given profile (nil: empty, i.e. first run).
func newSetupEnv(t *testing.T, start *profile.Profile) (*env, string, *[]*profile.Profile) {
	t.Helper()
	e := newEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.yaml")
	var saved []*profile.Profile
	if start == nil {
		start = &profile.Profile{}
	}
	h, err := New(Deps{Store: e.st, Profile: start, Config: e.cfg, Tracks: e.trk,
		Now: func() time.Time { return testNow }, ProfilePath: path, DataDir: dir,
		OnProfileSaved: func(p *profile.Profile) error { saved = append(saved, p); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h
	_, body := e.get("/setup")
	m := csrfRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no csrf token on /setup")
	}
	e.token = m[1]
	return e, path, &saved
}

// postCV sends a multipart form, as the browser does for a file upload.
func (e *env) postCV(fileName string, data []byte, text, token string) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField(csrfField, token)
	if text != "" {
		_ = mw.WriteField("cv_text", text)
	}
	if fileName != "" {
		fw, _ := mw.CreateFormFile("cv", fileName)
		_, _ = fw.Write(data)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/setup/cv", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return e.do(req)
}

func validProfileForm() url.Values {
	return url.Values{
		"name": {"Ana Lima"}, "years": {"7,5"}, "current": {"senior"}, "accept": {"senior", "staff"},
		"github":   {"https://github.com/analima"},
		"currency": {"USD"}, "contract": {"contractor", "pj"},
		"floor_usd": {"5000"}, "floor_brl": {"20.000"}, "tz": {"4"},
		"family_platform": {"1"}, "family_infra": {"0.5"}, "family_frontend": {"0"},
		"goal_usd_pay": {"1"}, "goal_early_stage": {"0.3"}, "goal_web3_infra": {"0"},
		"skill_name":  {"Golang", "kubernetes", "terraform", "", "cobol"},
		"skill_level": {"3", "2", "1", "1", "0"},
		"skill_years": {"6", "4,5", "", "", ""},
		"favorite":    {"Supabase, fly.io ,supabase"},
	}
}

func TestFirstRunRedirectsToSetup(t *testing.T) {
	e, _, _ := newSetupEnv(t, nil)
	rec := e.do(httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/setup" {
		t.Fatalf("GET / = %d to %q, want 303 to /setup", rec.Code, rec.Header().Get("Location"))
	}
	body := e.mustGet("/setup")
	mustContain(t, body, "Primeiro voo", `action="/setup/cv"`, `enctype="multipart/form-data"`, "Preencher sem CV")
	// Other pages still work, with a banner pointing to the setup.
	mustContain(t, e.mustGet("/tracks"), "perfil de exemplo", `href="/setup"`)
	// The example profile counts as not filled in.
	ex, err := profile.LoadProfile("../config/profile.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e2, _, _ := newSetupEnv(t, ex)
	if rec := e2.do(httptest.NewRequest(http.MethodGet, "/", nil)); rec.Code != http.StatusSeeOther {
		t.Errorf("example profile: GET / = %d, want redirect", rec.Code)
	}
}

func TestNoProfilePathKeepsFeed(t *testing.T) {
	e := newEnv(t) // no ProfilePath: tests and read-only use
	body := e.mustGet("/")
	mustNotContain(t, body, "perfil de exemplo")
}

func TestSetupCVUploadPrefillsForm(t *testing.T) {
	e, _, saved := newSetupEnv(t, nil)
	rec := e.postCV("cv.txt", []byte(setupCV), "", e.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /setup/cv = %d\n%s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	mustContain(t, body, "Lido: cv.txt", `value="Ana Lima"`, `value="https://github.com/analima"`,
		`<option value="senior" selected>`, `name="years" value="8"`, `name="skill_name" value="go"`, `name="skill_name" value="kubernetes"`)
	if len(*saved) != 0 {
		t.Error("reading the CV must not save the profile")
	}
}

func TestSetupCVPastedTextAndErrors(t *testing.T) {
	e, _, _ := newSetupEnv(t, nil)
	if rec := e.postCV("", nil, setupCV, e.token); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Lido: cv.txt") {
		t.Fatalf("pasted text = %d", rec.Code)
	}
	rec := e.postCV("", nil, "", e.token)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Envie o arquivo do CV") {
		t.Errorf("empty upload = %d", rec.Code)
	}
	rec = e.postCV("cv.docx", []byte("x"), "", e.token)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "formato não suportado") {
		t.Errorf("docx = %d", rec.Code)
	}
}

func TestSetupCVNeedsToken(t *testing.T) {
	e, _, _ := newSetupEnv(t, nil)
	if rec := e.postCV("cv.txt", []byte(setupCV), "", "wrong"); rec.Code != http.StatusForbidden {
		t.Errorf("multipart without a valid token = %d, want 403", rec.Code)
	}
}

func TestSetupCVKeepsPrivateCopy(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	h, err := New(Deps{Store: e.st, Profile: &profile.Profile{}, Config: e.cfg, Tracks: e.trk,
		Now: func() time.Time { return testNow }, ProfilePath: filepath.Join(dir, "profile.yaml"), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h
	_, body := e.get("/setup")
	tok := csrfRE.FindStringSubmatch(body)[1]
	if rec := e.postCV("meu-cv.txt", []byte(setupCV), "", tok); rec.Code != http.StatusOK {
		t.Fatalf("upload = %d", rec.Code)
	}
	for _, f := range []string{"cv.txt", "cv.extracted.txt"} {
		st, err := os.Stat(filepath.Join(dir, ".cockpit", "cv", f))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, want 0600", f, st.Mode().Perm())
		}
	}
}

func TestSaveProfileWritesAndRescores(t *testing.T) {
	e, path, saved := newSetupEnv(t, nil)
	rec := e.post("/setup", validProfileForm())
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?ok=profile" {
		t.Fatalf("POST /setup = %d to %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if len(*saved) != 1 {
		t.Fatalf("OnProfileSaved called %d times, want 1", len(*saved))
	}
	p, err := profile.LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Ana Lima" || p.Seniority.Current != model.SenioritySenior || len(p.Seniority.Accept) != 2 {
		t.Errorf("identity = %q %q %v", p.Name, p.Seniority.Current, p.Seniority.Accept)
	}
	if p.YearsExperience != 7.5 {
		t.Errorf("years = %v, want 7.5", p.YearsExperience)
	}
	if p.Skills["go"].Level != 3 || p.Skills["go"].Years != 6 {
		t.Errorf("Golang should be saved as go 3/6y, got %+v", p.Skills)
	}
	if p.Skills["kubernetes"].Years != 4.5 {
		t.Errorf("kubernetes years = %v, want 4.5 (typed with a comma)", p.Skills["kubernetes"].Years)
	}
	if _, ok := p.Skills["cobol"]; ok {
		t.Error("level 0 removes the skill")
	}
	if p.Compensation.Floor["BRL_month"] != 20000 || p.Compensation.Floor["USD_month"] != 5000 {
		t.Errorf("floors = %v", p.Compensation.Floor)
	}
	if p.TargetFamilies["platform"] != 1 || p.TargetFamilies["infra"] != 0.5 || p.TargetFamilies["frontend"] != 0 {
		t.Errorf("families = %v", p.TargetFamilies)
	}
	if p.Goals["usd_pay"] != 1 || p.Goals["web3_infra"] != 0 {
		t.Errorf("goals = %v", p.Goals)
	}
	if strings.Join(p.Companies.Favorite, ",") != "supabase,fly.io" {
		t.Errorf("favorites = %v", p.Companies.Favorite)
	}
	// The server now uses the new profile: no redirect, success message shown.
	body := e.mustGet("/?ok=profile")
	mustContain(t, body, "Perfil salvo")
	mustNotContain(t, body, "perfil de exemplo")
	// Editing shows the saved values.
	mustContain(t, e.mustGet("/setup"), `value="Ana Lima"`, `name="skill_name" value="go"`)
}

func TestSaveProfileValidation(t *testing.T) {
	e, path, saved := newSetupEnv(t, nil)
	f := validProfileForm()
	f.Set("name", "")
	f.Set("years", "muitos")
	f.Del("accept")
	f.Set("floor_usd", "muito")
	f.Set("family_platform", "0")
	f.Set("family_infra", "0")
	f["skill_level"] = []string{"9", "0", "0", "0", "0"}
	f.Set("github", "github.com/x")
	rec := e.post("/setup", f)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid form = %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body, "Informe seu nome", "ao menos uma senioridade", "Pisos salariais",
		"ao menos uma área", "de 0 a 3", "Anos de experiência devem ser", "https://")
	// What was typed is kept.
	mustContain(t, body, `value="muito"`, `name="skill_name" value="Golang"`)
	if len(*saved) != 0 {
		t.Error("an invalid form must not be saved")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("profile.yaml written on error: %v", err)
	}
}

func TestSaveProfileWithoutPath(t *testing.T) {
	e := newEnv(t)
	rec := e.post("/setup", validProfileForm())
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "não tem um profile.yaml") {
		t.Errorf("save without ProfilePath = %d", rec.Code)
	}
}

func TestFeedRowIsALink(t *testing.T) {
	e := newEnv(t)
	mustContain(t, e.mustGet("/"), `<a class="row-link" href="/jobs/`, `<a class="cell-link" href="/jobs/`)
}

func TestWithFamilyUsesCurrentRules(t *testing.T) {
	if got := withFamily(model.Job{Title: "Software Engineer, Compute"}).Family; got != model.FamilyBackend {
		t.Errorf("family = %q, want backend", got)
	}
	if got := withFamily(model.Job{Title: "Software Engineer", Family: model.FamilyData}).Family; got != model.FamilyData {
		t.Errorf("a stored family must be kept, got %q", got)
	}
}
