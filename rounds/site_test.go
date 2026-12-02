package rounds

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// fakeWeb serves pages by host and path for every https URL the client asks
// for, so the site code runs unchanged against made-up domains.
type fakeWeb map[string]string // "host/path" → body

func (f fakeWeb) client(t *testing.T) *collectors.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := f[r.Host+r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	c := collectors.NewClient("test")
	c.MaxRetries, c.MinGap = 0, 0
	c.HTTP = &http.Client{Timeout: 5 * time.Second, Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Host = r.URL.Host
		r.URL.Scheme, r.URL.Host = "http", target.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	return c
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolveDomain(t *testing.T) {
	web := fakeWeb{
		// vereda.com.br does not exist; vereda.com is parked; vereda.ai is it.
		"vereda.com/":       `<title>vereda.com is for sale</title>`,
		"vereda.ai/":        `<html lang="en"><head><meta property="og:site_name" content="Vereda Agro"><title>Home</title></head></html>`,
		"inner-ai.com.br/":  `<html lang="pt-BR"><title>Inner AI | Assistente</title></html>`,
		"maple.com/":        `<html lang="en"><title>Maple Syrup Co.</title></html>`,
		"other.com.br/":     `<title>Something else</title>`,
		"first-answer.ai/":  `<title>First Answer</title>`,
		"firstanswer.com/":  `<title>Unrelated</title>`,
		"firstanswer.ai/":   `<title>Nope</title>`,
		"firstanswer.io/":   ``,
		"firstanswer.app/":  `<title>Other</title>`,
		"firstanswer.co/":   `<title>Other</title>`,
		"firstanswer.tech/": `<title>Other</title>`,
	}
	c := web.client(t)
	tests := []struct {
		name, host string
		br         bool
	}{
		{"Vereda", "vereda.ai", false},
		{"Inner AI", "inner-ai.com.br", true},
		{"Maple", "maple.com", false},
		{"First Answer", "first-answer.ai", false},
	}
	for _, tt := range tests {
		host, br, err := ResolveDomain(context.Background(), c, tt.name)
		if err != nil || host != tt.host || br != tt.br {
			t.Errorf("%s: host=%q br=%v err=%v", tt.name, host, br, err)
		}
	}
	if _, _, err := ResolveDomain(context.Background(), c, "Zeta"); err != ErrNoSite {
		t.Errorf("err = %v", err)
	}
}

func TestDomainGuesses(t *testing.T) {
	got := domainGuesses("Ação Ágil")
	if len(got) != 2*len(tlds) || got[0] != "acaoagil.com.br" || got[len(tlds)] != "acao-agil.com.br" {
		t.Errorf("got %v", got)
	}
	if domainGuesses("!!") != nil {
		t.Error("no words, no guesses")
	}
}

func TestFindContacts(t *testing.T) {
	web := fakeWeb{
		"vereda.com.br/": `<html><body>
			<a href="/carreiras">Trabalhe conosco</a> <a href="/contato">Contato</a> <a href="/logo.png">x</a>
			<a href="https://www.linkedin.com/company/vereda-agro/">in</a>
			<a href="https://outro.com/careers">fora</a>
			<script>{"email":">contato@vereda.com.br"}</script>
			<p>suporte: help&#64;vereda.com.br · privacidade@vereda.com.br · icon@2x.png · dev@sentry.io</p></body></html>`,
		"vereda.com.br/carreiras": `<a href="https://jobs.lever.co/vereda/abc">Vagas</a> Mande seu CV para <a href="mailto:talentos@vereda.com.br">talentos</a>`,
		"vereda.com.br/contato":   `Fale com ana.souza@vereda.com e contato@vereda.com.br`,
	}
	f, err := FindContacts(context.Background(), web.client(t), "vereda.com.br")
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Contact{
		{Email: "talentos@vereda.com.br", Kind: model.ContactHiring, Page: "https://vereda.com.br/carreiras"},
		{Email: "ana.souza@vereda.com", Kind: model.ContactPerson, Page: "https://vereda.com.br/contato"},
		{Email: "contato@vereda.com.br", Kind: model.ContactGeneral, Page: "https://vereda.com.br/"},
		{Email: "help@vereda.com.br", Kind: model.ContactGeneral, Page: "https://vereda.com.br/"},
	}
	if !reflect.DeepEqual(f.Emails, want) {
		t.Errorf("emails = %+v", f.Emails)
	}
	if f.CareersURL != "https://vereda.com.br/carreiras" || f.ATS != "lever" || f.ATSSlug != "vereda" ||
		f.LinkedIn != "https://www.linkedin.com/company/vereda-agro" {
		t.Errorf("got %+v", f)
	}
}

func TestFindContactsFallbackPaths(t *testing.T) {
	web := fakeWeb{
		"acme.io/":         `<h1>Acme</h1>`,
		"acme.io/careers":  `<a href="https://job-boards.greenhouse.io/acme/jobs/1">job</a> jobs@acme.io`,
		"acme.io/contato":  `hello@acme.io`,
		"acme.io/contact":  `hello@acme.io`,
		"acme.io/carreira": `never read`,
	}
	f, err := FindContacts(context.Background(), web.client(t), "acme.io")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Emails) != 2 || f.Emails[0].Email != "jobs@acme.io" || f.ATS != "greenhouse" || f.ATSSlug != "acme" ||
		f.CareersURL != "https://acme.io/careers" {
		t.Errorf("got %+v", f)
	}
	if _, err := FindContacts(context.Background(), web.client(t), "down.example"); err == nil {
		t.Error("site down should fail")
	}
	if _, err := FindContacts(context.Background(), web.client(t), " "); err == nil {
		t.Error("empty domain should fail")
	}
}

func TestClassify(t *testing.T) {
	for local, want := range map[string]string{
		"vagas": model.ContactHiring, "careers": model.ContactHiring, "rh": model.ContactHiring, "people": model.ContactHiring,
		"joao": model.ContactPerson, "maria.silva": model.ContactPerson,
		"contato": model.ContactGeneral, "hello": model.ContactGeneral, "x123": model.ContactGeneral,
	} {
		if got := classify(local); got != want {
			t.Errorf("classify(%q) = %s, want %s", local, got, want)
		}
	}
}

func TestLinkedInSearch(t *testing.T) {
	if got := LinkedInSearch("Inner AI", "CEO"); !strings.HasSuffix(got, "keywords=CEO+Inner+AI") {
		t.Errorf("got %s", got)
	}
}
