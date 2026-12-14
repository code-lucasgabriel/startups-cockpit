package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

func TestAddCompany(t *testing.T) {
	// Greenhouse has the boards "newco" and "acmecloud"; nothing else exists.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gh/v1/boards/newco/jobs", "/gh/v1/boards/acmecloud/jobs":
			io.WriteString(w, `{"jobs":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cfg := profile.DefaultConfig()
	cfg.Sources = []profile.Source{
		{Name: "greenhouse", Enabled: true, Slugs: []string{"acmecloud"}, Params: map[string]string{"base_url": srv.URL + "/gh"}},
		{Name: "lever", Enabled: true, Params: map[string]string{"base_url": srv.URL + "/lv"}},
		{Name: "ashby", Enabled: true, Params: map[string]string{"base_url": srv.URL + "/ab"}},
	}
	a, _ := newTestApp(t, cfg)
	ctx := context.Background()

	// Found from the domain: stored as a manual company with its board.
	res, err := a.AddCompany(ctx, "New Co", "https://www.newco.io", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Detected || res.Already || res.Company.ATS != "greenhouse" || res.Company.ATSSlug != "newco" {
		t.Fatalf("add = %+v", res)
	}
	got, err := a.Store.GetCompany("new-co")
	if err != nil || got.Source != ManualSource || got.ATSSlug != "newco" {
		t.Fatalf("stored = %+v, %v", got, err)
	}
	// Adding it again, under another name, finds the same board.
	if res, err := a.AddCompany(ctx, "NewCo Inc", "", "newco"); err != nil || !res.Already {
		t.Errorf("again = %+v, %v", res, err)
	}
	// A board the config already collects is not stored.
	if res, err := a.AddCompany(ctx, "Acme Cloud", "", "acmecloud"); err != nil || !res.Already {
		t.Errorf("config board = %+v, %v", res, err)
	}
	if _, err := a.Store.GetCompany("acme-cloud"); err == nil {
		t.Error("a config board was stored as a company")
	}
	// No board: stored without one, so detection can retry later.
	res, err = a.AddCompany(ctx, "Ghost Labs", "ghost.dev", "")
	if err != nil || res.Detected || res.Already {
		t.Fatalf("no board = %+v, %v", res, err)
	}
	pending, _ := a.Store.ListCompanies(store.WithoutATS)
	if len(pending) != 1 || pending[0].ID != "ghost-labs" {
		t.Errorf("pending = %+v", pending)
	}
	if _, err := a.AddCompany(ctx, "  ", "", ""); err == nil {
		t.Error("empty name: no error")
	}
}

func TestSearchPrompt(t *testing.T) {
	a, _ := newTestApp(t, profile.DefaultConfig())
	a.Profile.Companies.Favorite = []string{"Acme"}
	a.Profile.Companies.Blocked = []string{"Evil Corp"}
	a.Profile.Skills = map[string]profile.Skill{"go": {Level: 4}, "kubernetes": {Level: 3}, "php": {Level: 1}}
	a.Profile.Seniority.Accept = []model.Seniority{model.Seniority("mid")}
	got := a.SearchPrompt("/home/me/cockpit")
	for _, want := range []string{
		"/home/me/cockpit",
		`./bin/cockpit company "<Nome da empresa>" -domain <site.com> -slug <slug do quadro>`,
		"./bin/cockpit collect greenhouse lever ashby",
		"Minhas skills mais fortes: go, kubernetes.",
		"busque parecidas): Acme.", "Nunca sugira: Evil Corp.",
		"Não invente slugs",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "php") || strings.Contains(got, a.Profile.Name) && a.Profile.Name != "" {
		t.Errorf("prompt has a weak skill or the person's name:\n%s", got)
	}
}
