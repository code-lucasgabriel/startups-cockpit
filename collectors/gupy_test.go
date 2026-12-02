package collectors

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func gupyTestServer(t *testing.T) (string, func() []string) {
	srv, seen := boardServer(t, map[string]string{
		"/api/job-search/jobs?jobName=desenvolvedor&limit=2&offset=0": "gupy/desenvolvedor_0.json",
		"/api/job-search/jobs?jobName=desenvolvedor&limit=2&offset=2": "gupy/desenvolvedor_2.json",
		"/api/job-search/jobs?jobName=backend&limit=2&offset=0":       "gupy/backend_0.json",
	})
	return srv.URL, seen
}

func TestNewGupy(t *testing.T) {
	if _, err := NewGupy(profile.Source{Slugs: []string{"go"}}, nil); err == nil {
		t.Error("nil client should fail")
	}
	if _, err := NewGupy(profile.Source{Slugs: []string{" "}}, testClient()); err == nil {
		t.Error("no queries should fail")
	}
	c, err := NewGupy(profile.Source{Slugs: []string{"desenvolvedor", " backend "}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	g := c.(*Gupy)
	if g.Name() != "gupy" || !g.RemoteOnly || g.MaxPages != 5 || g.PageSize != 100 || !reflect.DeepEqual(g.Queries, []string{"desenvolvedor", "backend"}) {
		t.Errorf("got %+v", g)
	}
	c, _ = NewGupy(profile.Source{Slugs: []string{"go"}, Params: map[string]string{"remote_only": "FALSE", "max_pages": "1"}}, testClient())
	if g := c.(*Gupy); g.RemoteOnly || g.MaxPages != 1 {
		t.Errorf("got %+v", g)
	}
}

func TestGupyFetchPaginatesRemoteOnly(t *testing.T) {
	base, seen := gupyTestServer(t)
	g := &Gupy{Client: testClient(), BaseURL: base, Queries: []string{"desenvolvedor", "backend"}, RemoteOnly: true, PageSize: 2, MaxPages: 5}
	jobs, err := g.Fetch(context.Background())
	if err != nil {
		t.Fatalf("err=%v requests=%v", err, seen())
	}
	if len(seen()) != 3 {
		t.Errorf("requests = %v", seen())
	}
	if len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3 (on-site dropped, duplicate kept once)", len(jobs))
	}
	tests := []struct {
		name  string
		want  map[string]any
		extra map[string]string
		at    time.Time
	}{
		{
			name: "clt remote",
			want: map[string]any{
				"Source": "gupy", "ExternalID": "8010001", "Company": "Lambda Bank", "CompanySlug": "lambdabank",
				"Title": "Pessoa Desenvolvedora Backend Sênior (Go)", "URL": "https://lambdabank.gupy.io/jobs/8010001?jobBoardSource=gupy_portal",
				"Location": "Brasil", "Remote": true, "Description": "Venha fazer parte do time de Pagamentos!",
				"Tags": []string{"hq:BR"},
			},
			extra: map[string]string{
				"workplace_type": "remote", "gupy_type": "vacancy_type_effective", "contract_hint": "clt",
				"career_page": "https://lambdabank.gupy.io",
			},
			at: time.Date(2024, 11, 29, 13, 45, 10, 123e6, time.UTC),
		},
		{
			name: "pj, page 2, custom career domain",
			want: map[string]any{
				"ExternalID": "8010003", "Company": "Nu Saúde", "CompanySlug": "nu-saúde",
				"Location": "Recife, Pernambuco, Brasil", "Description": "React Native & Kotlin",
			},
			extra: map[string]string{
				"workplace_type": "remote", "gupy_type": "vacancy_type_legal_entity", "contract_hint": "pj",
				"career_page": "https://carreiras.nusaude.example.com",
			},
			at: time.Date(2024, 11, 27, 8, 0, 0, 0, time.UTC),
		},
		{
			name: "second query, sparse",
			want: map[string]any{
				"ExternalID": "8010004", "Company": "Xi Logística", "CompanySlug": "xilog", // from the job URL: no career page
				"Location": "Remoto", "Remote": true, "Description": "",
			},
			extra: map[string]string{"workplace_type": "remote", "gupy_type": "vacancy_type_talent_pool"},
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j := jobs[i]
			boardCheck(t, j, tt.want)
			if !reflect.DeepEqual(j.Extra, tt.extra) || !j.PostedAt.Equal(tt.at) {
				t.Errorf("extra=%v at=%v", j.Extra, j.PostedAt)
			}
		})
	}
}

func TestGupyFetchAllWorkplaces(t *testing.T) {
	base, _ := gupyTestServer(t)
	g := &Gupy{Client: testClient(), BaseURL: base, Queries: []string{"desenvolvedor"}, PageSize: 2, MaxPages: 5}
	jobs, err := g.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("jobs = %d", len(jobs))
	}
	boardCheck(t, jobs[1], map[string]any{"Company": "Mu Varejo", "Remote": false, "Location": "Campinas, São Paulo, Brasil"})
	if jobs[1].Extra["workplace_type"] != "on-site" {
		t.Errorf("extra = %v", jobs[1].Extra)
	}
}

func TestGupyMaxPagesAndDefaults(t *testing.T) {
	base, seen := gupyTestServer(t)
	g := &Gupy{Client: testClient(), BaseURL: base, Queries: []string{"desenvolvedor"}, RemoteOnly: true, PageSize: 2, MaxPages: 1}
	jobs, err := g.Fetch(context.Background())
	if err != nil || len(jobs) != 1 || len(seen()) != 1 {
		t.Errorf("jobs=%d err=%v requests=%v", len(jobs), err, seen())
	}
	// PageSize 0 falls back to 100.
	g = &Gupy{Client: testClient(), BaseURL: base, Queries: []string{"x"}}
	if _, err := g.Fetch(context.Background()); !IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	if got := seen(); got[len(got)-1] != "/api/job-search/jobs?jobName=x&limit=100&offset=0" {
		t.Errorf("last request = %s", got[len(got)-1])
	}
}

func TestGupyErrors(t *testing.T) {
	g := &Gupy{Client: testClient(), BaseURL: boardStatusServer(t, 200, `{"data":"x"}`).URL, Queries: []string{"go"}}
	if _, err := g.Fetch(context.Background()); err == nil {
		t.Error("bad json should fail")
	}
}

func TestGupySlug(t *testing.T) {
	tests := []struct{ url, name, want string }{
		{"https://acme.gupy.io", "Acme", "acme"},
		{"https://ACME.gupy.io/", "Acme", "acme"},
		{"https://a.b.gupy.io", "A B", "a-b"},
		{"https://acme.example.com", "Acme S.A.", "acme-s-a"},
		{"", "Beta", "beta"},
		{"://bad", "Gamma", "gamma"},
	}
	for _, tt := range tests {
		if got := gupySlug(tt.url, tt.name); got != tt.want {
			t.Errorf("gupySlug(%q, %q) = %q, want %q", tt.url, tt.name, got, tt.want)
		}
	}
}

// The job-search endpoint leaves careerPageUrl empty and spells the PJ type
// without "type_"; the slug then comes from the job URL's subdomain.
func TestMapGupyJobSearchShape(t *testing.T) {
	r := mapGupy(gupyJob{
		ID: "12955914", Name: "DESENVOLVEDOR FULL STACK SR", CareerPageName: "Stefanini Group",
		JobURL:        "https://stefanini.gupy.io/job/eyJqb2JJZCI6MTI5NTU5MTR9?jobBoardSource=gupy_portal",
		WorkplaceType: "remote", Type: "vacancy_legal_entity",
	})
	if r.CompanySlug != "stefanini" || r.Extra["contract_hint"] != "pj" || !r.Remote || r.Location != "Remoto" {
		t.Errorf("got %+v", r)
	}
}
