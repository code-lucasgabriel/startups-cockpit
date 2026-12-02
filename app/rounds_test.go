package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// sitesTransport answers https requests to made-up startup domains from
// pages, and sends everything else (the local news server) through next.
type sitesTransport struct {
	pages map[string]string // "host/path" → body
	next  http.RoundTripper
	srv   *httptest.Server
}

func (s sitesTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		return s.next.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	r.Header.Set("X-Site", r.URL.Host)
	u, _ := url.Parse(s.srv.URL)
	r.URL.Scheme, r.URL.Host = "http", u.Host
	return s.next.RoundTrip(r)
}

func TestCollectRounds(t *testing.T) {
	pages := map[string]string{
		"vereda.com.br/":          `<html lang="pt-BR"><title>Vereda</title><a href="/carreiras">Carreiras</a></html>`,
		"vereda.com.br/carreiras": `<a href="https://jobs.ashbyhq.com/vereda">vagas</a> talentos@vereda.com.br`,
	}
	sites := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.Header.Get("X-Site")+r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	defer sites.Close()
	news := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Query().Get("q"), `"rodada seed"`) {
			w.Write([]byte(`<rss><channel></channel></rss>`))
			return
		}
		w.Write([]byte(`<rss><channel>
<item><title>Vereda capta R$ 30 milhões em rodada seed - Startups</title><link>https://n/1</link><pubDate>Mon, 03 Nov 2026 10:00:00 GMT</pubDate></item>
<item><title>Zzyzx Labs capta R$ 2 milhões em rodada pré-seed - Startups</title><link>https://n/2</link><pubDate>Sun, 02 Nov 2026 10:00:00 GMT</pubDate></item>
</channel></rss>`))
	}))
	defer news.Close()

	cfg := profile.DefaultConfig()
	cfg.Sources = []profile.Source{{Name: RoundsSource, Enabled: true, Params: map[string]string{"base_url": news.URL, "funds": "Kaszek"}}}
	a, _ := newTestApp(t, cfg)
	a.Client.HTTP.Transport = sitesTransport{pages: pages, next: a.Client.HTTP.Transport, srv: sites}

	rep, err := a.Collect(context.Background(), RoundsSource)
	if err != nil {
		t.Fatal(err)
	}
	r := rep.Sources[0]
	if r.Err != nil || r.Found != 2 || r.Startups != 2 || r.New != 0 || r.Companies != 2 || r.Detected != 1 {
		t.Fatalf("report = %+v", r)
	}
	v, err := a.Store.GetStartup("vereda")
	if err != nil {
		t.Fatal(err)
	}
	if v.Domain != "vereda.com.br" || !v.DomainSure || !v.Brazil || v.ATS != "ashby" || v.ATSSlug != "vereda" ||
		len(v.Emails) != 1 || v.Emails[0].Email != "talentos@vereda.com.br" || v.CheckedAt.IsZero() || v.Status != model.LeadNew {
		t.Errorf("vereda = %+v", v)
	}
	z, _ := a.Store.GetStartup("zzyzxlabs")
	if z.Domain != "" || z.CheckError == "" || z.CheckedAt.IsZero() {
		t.Errorf("zzyzx = %+v", z)
	}
	// The startup's job board is now collected like any registry company.
	cos, _ := a.Store.ListCompanies(store.AnyATS)
	if len(cos) != 1 || cos[0].ATS != "ashby" || cos[0].ATSSlug != "vereda" || cos[0].Source != RoundsSource {
		t.Errorf("companies = %+v", cos)
	}

	// The user sets the domain of the startup the guess missed.
	z.Domain, z.DomainSure = "vereda.com.br", true
	if err := a.Store.PutStartup(z); err != nil {
		t.Fatal(err)
	}
	z, err = a.CheckStartup(context.Background(), "zzyzxlabs")
	if err != nil || len(z.Emails) != 1 || z.CheckError != "" {
		t.Errorf("recheck = %+v %v", z, err)
	}

	// A second run finds nothing new and reads no site again (all fresh).
	rep, err = a.Collect(context.Background(), RoundsSource)
	if err != nil || rep.Sources[0].Startups != 0 || rep.Sources[0].Companies != 0 {
		t.Errorf("second run = %+v %v", rep.Sources, err)
	}
	if !isKnownSource(RoundsSource) || !strings.Contains(strings.Join(KnownSources(), ","), RoundsSource) {
		t.Error("rounds should be a known source")
	}
}
