package collectors

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// ghServer serves three pages of backend-br/vagas linked by Link headers,
// and one page for frontendbr/vagas.
func ghServer(t *testing.T) (*httptest.Server, func() []*http.Request) {
	t.Helper()
	var mu sync.Mutex
	var reqs []*http.Request
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.Clone(context.Background()))
		mu.Unlock()
		switch r.URL.Path {
		case "/repos/backend-br/vagas/issues", "/repositories/1/issues":
			page := r.URL.Query().Get("page")
			if page == "" {
				page = "1"
			}
			next := map[string]string{"1": "2", "2": "3"}[page]
			if next != "" {
				w.Header().Set("Link", fmt.Sprintf(
					`<%s/repositories/1/issues?state=open&per_page=100&page=%s>; rel="next", <%s/repositories/1/issues?state=open&per_page=100&page=3>; rel="last"`,
					srv.URL, next, srv.URL))
			}
			w.Write(boardFixture(t, "github/issues_page"+page+".json"))
		case "/repos/frontendbr/vagas/issues":
			w.Write([]byte(`[{"html_url":"https://github.com/frontendbr/vagas/issues/5","number":5,"title":"Frontend React Developer at Gamma","labels":[],"created_at":"2024-11-01T00:00:00Z","body":"React"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []*http.Request {
		mu.Lock()
		defer mu.Unlock()
		return append([]*http.Request(nil), reqs...)
	}
}

func TestNewGitHubIssues(t *testing.T) {
	if _, err := NewGitHubIssues(profile.Source{Slugs: []string{"a/b"}}, nil); err == nil {
		t.Error("nil client should fail")
	}
	if _, err := NewGitHubIssues(profile.Source{}, testClient()); err == nil {
		t.Error("no slugs should fail")
	}
	for _, bad := range []string{"noslash", "a/b/c", "/b", "a/"} {
		if _, err := NewGitHubIssues(profile.Source{Slugs: []string{bad}}, testClient()); err == nil {
			t.Errorf("slug %q should fail", bad)
		}
	}
	c, err := NewGitHubIssues(profile.Source{
		Slugs:  []string{" backend-br/vagas ", "frontendbr/vagas/"},
		Params: map[string]string{"token": "tkn", "max_pages": "2"},
	}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	g := c.(*GitHubIssues)
	if g.Name() != "github" || g.Token != "tkn" || g.MaxPages != 2 || !reflect.DeepEqual(g.Repos, []string{"backend-br/vagas", "frontendbr/vagas"}) {
		t.Errorf("got %+v", g)
	}
}

func TestGitHubIssuesFetchPaginates(t *testing.T) {
	srv, reqs := ghServer(t)
	g := &GitHubIssues{Client: testClient(), BaseURL: srv.URL, Repos: []string{"backend-br/vagas", "frontendbr/vagas"}, Token: "secret", MaxPages: 3}
	jobs, err := g.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := len(reqs()); got != 4 {
		t.Errorf("requests = %d, want 4", got)
	}
	for _, r := range reqs() {
		if r.Header.Get("Accept") != "application/vnd.github+json" || r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("User-Agent") != "cockpit-test/1.0" {
			t.Errorf("headers = %v", r.Header)
		}
	}
	if first := reqs()[0].URL.RequestURI(); first != "/repos/backend-br/vagas/issues?state=open&per_page=100" {
		t.Errorf("first request = %s", first)
	}
	if len(jobs) != 4 {
		t.Fatalf("jobs = %d, want 4 (PR skipped)", len(jobs))
	}

	tests := []struct {
		name  string
		want  map[string]any
		tags  []string
		extra map[string]string
		at    time.Time
	}{
		{
			name: "remote label, na pattern",
			want: map[string]any{
				"Source": "github", "ExternalID": "backend-br/vagas#12001", "Company": "Acme Pagamentos", "CompanySlug": "acme-pagamentos",
				"Title": "Desenvolvedor Backend Go Sênior", "URL": "https://github.com/backend-br/vagas/issues/12001",
				"Location": "Remoto", "Remote": true,
				"Description": "## Nossa empresa\n\nA Acme Pagamentos...\n\n## Requisitos\n\n- Go\n- PostgreSQL",
			},
			tags: []string{"remoto", "pj", "sênior", "go", "hq:BR"},
			extra: map[string]string{
				"repo": "backend-br/vagas", "author": "recrutadora-acme",
				"title": "[Remoto] Desenvolvedor Backend Go Sênior na Acme Pagamentos",
			},
			at: time.Date(2024, 11, 30, 12, 0, 0, 0, time.UTC),
		},
		{
			name: "city bracket, @ pattern, page 2",
			want: map[string]any{
				"ExternalID": "backend-br/vagas#11990", "Company": "Beta Seguros", "Title": "Backend Developer",
				"Location": "São Paulo", "Remote": false,
			},
			tags: []string{"clt", "híbrido", "hq:BR"},
			extra: map[string]string{
				"repo": "backend-br/vagas", "author": "rh-beta",
				"title": "[São Paulo] [CLT] Backend Developer @ Beta Seguros (Híbrido)",
			},
			at: time.Date(2024, 11, 28, 9, 30, 0, 0, time.UTC),
		},
		{
			name: "no company pattern, page 3",
			want: map[string]any{
				"ExternalID": "backend-br/vagas#11980", "Company": "", "CompanySlug": "",
				"Title": "Vaga para pessoa desenvolvedora Node.js", "Location": "Remoto", "Remote": true,
				"Description": "Detalhes por e-mail.",
			},
			tags:  []string{"remote", "hq:BR"},
			extra: map[string]string{"repo": "backend-br/vagas", "author": "anon", "title": "Vaga para pessoa desenvolvedora Node.js"},
			at:    time.Date(2024, 11, 27, 9, 30, 0, 0, time.UTC),
		},
		{
			name:  "second repo, at pattern",
			want:  map[string]any{"ExternalID": "frontendbr/vagas#5", "Company": "Gamma", "Title": "Frontend React Developer", "Location": "", "Remote": false},
			tags:  []string{"hq:BR"},
			extra: map[string]string{"repo": "frontendbr/vagas", "title": "Frontend React Developer at Gamma"},
			at:    time.Date(2024, 11, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j := jobs[i]
			boardCheck(t, j, tt.want)
			if !reflect.DeepEqual(j.Tags, tt.tags) || !reflect.DeepEqual(j.Extra, tt.extra) || !j.PostedAt.Equal(tt.at) {
				t.Errorf("tags=%v extra=%v at=%v", j.Tags, j.Extra, j.PostedAt)
			}
		})
	}
}

func TestGitHubIssuesMaxPagesAndNoToken(t *testing.T) {
	srv, reqs := ghServer(t)
	g := &GitHubIssues{Client: testClient(), BaseURL: srv.URL, Repos: []string{"backend-br/vagas"}, MaxPages: 2}
	jobs, err := g.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || len(reqs()) != 2 {
		t.Errorf("jobs=%d requests=%d, want 2 and 2", len(jobs), len(reqs()))
	}
	if reqs()[0].Header.Get("Authorization") != "" {
		t.Error("no token should send no Authorization")
	}
}

func TestGitHubIssuesErrors(t *testing.T) {
	srv, _ := ghServer(t)
	g := &GitHubIssues{Client: testClient(), BaseURL: srv.URL, Repos: []string{"nobody/nothing"}, MaxPages: 1}
	if _, err := g.Fetch(context.Background()); !IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	g.BaseURL = boardStatusServer(t, 200, `{"message":"x"}`).URL
	if _, err := g.Fetch(context.Background()); err == nil {
		t.Error("object should fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	slow := testClient()
	slow.MinGap = time.Hour
	slow.last = map[string]time.Time{"127.0.0.1": time.Now()}
	g = &GitHubIssues{Client: slow, BaseURL: "http://127.0.0.1", Repos: []string{"a/b"}}
	if _, err := g.Fetch(ctx); err == nil {
		t.Error("cancelled context should fail")
	}
}

func TestGitHubNextLink(t *testing.T) {
	tests := []struct{ in, want string }{
		{`<https://api.github.com/x?page=2>; rel="next", <https://api.github.com/x?page=9>; rel="last"`, "https://api.github.com/x?page=2"},
		{`<https://api.github.com/x?page=1>; rel="prev", <https://api.github.com/x?page=3>; rel="next"`, "https://api.github.com/x?page=3"},
		{`<https://api.github.com/x?page=1>; rel="first"`, ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := ghNextLink(tt.in); got != tt.want {
			t.Errorf("ghNextLink(%q) = %q", tt.in, got)
		}
	}
	if ghHost("https://api.github.com/repos/x") != "api.github.com" || ghHost("host:8080/x") != "host:8080" {
		t.Error("ghHost")
	}
}

func TestParseGitHubTitle(t *testing.T) {
	tests := []struct {
		in       string
		brackets []string
		role     string
		company  string
	}{
		{"[Remoto] Dev Backend na Acme", []string{"Remoto"}, "Dev Backend", "Acme"},
		{"Backend Developer @ Acme", nil, "Backend Developer", "Acme"},
		{"Backend Developer @Acme Corp.", nil, "Backend Developer", "Acme Corp"},
		{"[Remoto][PJ] Engenheiro de Dados no Banco Delta", []string{"Remoto", "PJ"}, "Engenheiro de Dados", "Banco Delta"},
		{"(Remoto) Desenvolvedor Python pela Epsilon - ", []string{"Remoto"}, "Desenvolvedor Python", "Epsilon"},
		{"[SP] SRE at Zeta [CLT]", []string{"SP"}, "SRE", "Zeta"},
		{"Dev na área de dados na Eta", nil, "Dev na área de dados", "Eta"},
		{"[Remoto] Desenvolvedor Go Pleno", []string{"Remoto"}, "Desenvolvedor Go Pleno", ""},
		{"Dev @ [Confidencial]", nil, "Dev @ [Confidencial]", ""},
		{"", nil, "", ""},
	}
	for _, tt := range tests {
		b, r, c := ParseGitHubTitle(tt.in)
		if !reflect.DeepEqual(b, tt.brackets) || r != tt.role || c != tt.company {
			t.Errorf("%q = (%q, %q, %q), want (%q, %q, %q)", tt.in, b, r, c, tt.brackets, tt.role, tt.company)
		}
	}
}
