package web

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// newStartupsEnv seeds three startups and records CheckStartup calls.
func newStartupsEnv(t *testing.T) (*env, func() []string) {
	t.Helper()
	e := newEnv(t)
	for _, st := range []model.Startup{
		{ID: "vereda", Name: "Vereda", Domain: "vereda.com.br", DomainSure: true, Brazil: true, Stage: "seed",
			Amount: "R$ 30 milhões", Investors: []string{"Kaszek"}, Headline: "Vereda capta R$ 30 milhões em rodada seed",
			NewsURL: "https://news.example/1", Outlet: "Startups", RoundAt: days(3), CheckedAt: days(1),
			Emails:     []model.Contact{{Email: "talentos@vereda.com.br", Kind: model.ContactHiring, Page: "https://vereda.com.br/"}},
			CareersURL: "https://jobs.ashbyhq.com/vereda", ATS: "ashby", ATSSlug: "vereda", FirstSeen: days(3)},
		{ID: "khal", Name: "Khal", Domain: "khal.com", Brazil: true, Headline: "Big Bets investe na Khal",
			NewsURL: "https://news.example/2", RoundAt: days(5), CheckedAt: days(1), FirstSeen: days(5)},
		{ID: "maple", Name: "Maple", Domain: "maple.com", Stage: "seed", Headline: "Maple raises seed",
			NewsURL: "https://news.example/3", RoundAt: days(2), FirstSeen: days(2)},
	} {
		if err := e.st.PutStartup(st); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var checked []string
	done := make(chan struct{}, 10)
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: e.cfg, Tracks: e.trk, Now: func() time.Time { return testNow },
		CheckStartup: func(_ context.Context, id string) error {
			mu.Lock()
			checked = append(checked, id)
			mu.Unlock()
			done <- struct{}{}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h
	e.token = e.csrfToken()
	return e, func() []string {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), checked...)
	}
}

func TestStartupsPage(t *testing.T) {
	e, _ := newStartupsEnv(t)
	body := e.mustGet("/startups")
	mustContain(t, body, "Startups com rodada recente", `aria-current="page">Startups</a>`,
		`<a href="https://vereda.com.br/"`, "R$ 30 milhões", `<span class="chip">Kaszek</span>`,
		"talentos@vereda.com.br", `href="mailto:talentos@vereda.com.br?subject=Engenharia%20de%20software%20na%20Vereda&amp;body=`,
		"vagas entram no feed", "Rascunho do e-mail", "Olá, time da Vereda!",
		"linkedin.com/search/results/people/?keywords=CEO&#43;founder&#43;Vereda",
		// Khal's site is a guess: the page asks to confirm it.
		"Site a confirmar", `action="/startups/khal/domain"`, `value="khal.com"`,
		"incluir exterior (1)")
	mustNotContain(t, body, "Maple")

	body = e.mustGet("/startups?abroad=1")
	mustContain(t, body, "Maple", "exterior?", "Site ainda não lido.", "só Brasil")
}

func TestStartupStatusAndNotes(t *testing.T) {
	e, _ := newStartupsEnv(t)
	res := e.post("/startups/vereda/status", url.Values{"to": {"contacted"}, "back": {"/startups?status="}}).Result()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/startups?ok=lead&status=" {
		t.Fatalf("status = %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	v, _ := e.st.GetStartup("vereda")
	if v.Status != model.LeadContacted || !v.ContactedAt.Equal(testNow) {
		t.Errorf("vereda = %+v", v)
	}
	mustContain(t, e.mustGet("/startups?status=contacted"), "Vereda", "contatada em")
	mustNotContain(t, e.mustGet("/startups?status=new"), "Vereda")

	e.post("/startups/vereda/status", url.Values{"to": {"discarded"}})
	mustNotContain(t, e.mustGet("/startups"), "talentos@vereda.com.br")
	if code := e.post("/startups/vereda/status", url.Values{"to": {"bogus"}}).Code; code != http.StatusUnprocessableEntity {
		t.Errorf("bad status = %d", code)
	}
	if code := e.post("/startups/nope/status", url.Values{"to": {"new"}}).Code; code != http.StatusNotFound {
		t.Errorf("unknown startup = %d", code)
	}

	e.post("/startups/khal/notes", url.Values{"notes": {"  falei com o CEO  "}})
	if k, _ := e.st.GetStartup("khal"); k.Notes != "falei com o CEO" {
		t.Errorf("notes = %q", k.Notes)
	}
}

func TestStartupDomainAndCheck(t *testing.T) {
	e, checked := newStartupsEnv(t)
	res := e.post("/startups/khal/domain", url.Values{"domain": {"https://www.Khal.com.br/sobre"}}).Result()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("domain = %d", res.StatusCode)
	}
	if got := checked(); len(got) != 1 || got[0] != "khal" {
		t.Errorf("checked = %v", got)
	}
	k, _ := e.st.GetStartup("khal")
	if k.Domain != "khal.com.br" || !k.DomainSure || !k.CheckedAt.IsZero() {
		t.Errorf("khal = %+v", k)
	}
	if code := e.post("/startups/khal/domain", url.Values{"domain": {"not a domain"}}).Code; code != http.StatusUnprocessableEntity {
		t.Errorf("bad domain = %d", code)
	}
	e.post("/startups/vereda/check", url.Values{})
	if got := checked(); len(got) != 2 || got[1] != "vereda" {
		t.Errorf("checked = %v", got)
	}
}

func TestCleanDomain(t *testing.T) {
	for in, want := range map[string]string{"vereda.com.br": "vereda.com.br", "HTTPS://www.Acme.io/x?y": "acme.io", "http://a-b.co": "a-b.co"} {
		if got, ok := cleanDomain(in); !ok || got != want {
			t.Errorf("cleanDomain(%q) = %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "acme", "-acme.com", "acme .com", "javascript:alert(1)"} {
		if _, ok := cleanDomain(in); ok {
			t.Errorf("cleanDomain(%q) accepted", in)
		}
	}
}
