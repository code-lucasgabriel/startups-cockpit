package rounds

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
)

// Real headlines from the Google News feed (December 2026).
func TestParseHeadline(t *testing.T) {
	tests := []struct {
		title, name, stage, amount, outlet string
		investors                          []string
	}{
		{"AMentoria capta R$ 1M em rodada Seed com Triaxis e Crescera - Startups", "AMentoria", "seed", "R$ 1M", "Startups", nil},
		{"Big Bets e Vivo investem na Khal, que automatiza call centers com AI - Brazil Journal", "Khal", "", "", "Brazil Journal", []string{"Big Bets"}},
		{"Avra capta US$ 6 milhões em rodada seed para ampliar P&D em IA de crédito e antifraude - Business Moment", "Avra", "seed", "US$ 6 milhões", "Business Moment", nil},
		{"Vereda capta R$ 30 milhões em rodada seed para transformar distribuição de insumos agrícolas no Brasil - Brasil Inovador", "Vereda", "seed", "R$ 30 milhões", "Brasil Inovador", nil},
		{"First Answer capta R$ 650 mil em rodada pré-seed e expande atuação - Brasil Inovador", "First Answer", "pre-seed", "R$ 650 mil", "Brasil Inovador", nil},
		{"Valor Capital lidera rodada Série A de US$ 18 milhões na fintech mexicana Aviva - Startupi", "Aviva", "series-a", "US$ 18 milhões", "Startupi", []string{"Valor Capital"}},
		{"G4 lidera Seed de R$ 5,5M da Gaio, de social selling - Startups", "Gaio", "seed", "R$ 5,5M", "Startups", nil},
		{"Com Kaszek, Omnichat faz as contas por cheque de R$ 200 milhões - Exame", "Omnichat", "", "R$ 200 milhões", "Exame", []string{"Kaszek"}},
		{"Primero faz seed pomposo R$ 62M para levar agentes de IA a grandes empresas - Startups", "Primero", "seed", "R$ 62M", "Startups", nil},
		{"Healthtech Rivio capta R$ 180 milhões e chega a R$ 1 bilhão - TV Sim Brasil", "Rivio", "", "R$ 180 milhões", "TV Sim Brasil", nil},
		{"Bloquo capta mais de R$ 20 milhões em rodada Seed para expandir infraestrutura de stablecoins - Startupi", "Bloquo", "seed", "R$ 20 milhões", "Startupi", nil},
		{"Inner AI levanta extensão do Seed com Vivo Ventures - Startups", "Inner AI", "seed", "", "Startups", nil},
		{"Coprod capta US$ 6 milhões em rodada pré-seed para levar hardware modular de robôs ao mercado - Unite.AI", "Coprod", "pre-seed", "US$ 6 milhões", "Unite.AI", nil},
	}
	funds := DefaultFunds
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, ok := ParseHeadline(tt.title, funds)
			if !ok {
				t.Fatalf("not parsed: %+v", r)
			}
			if r.Name != tt.name || r.Stage != tt.stage || r.Amount != tt.amount || r.Outlet != tt.outlet || !slices.Equal(r.Investors, tt.investors) {
				t.Errorf("got name=%q stage=%q amount=%q outlet=%q investors=%v", r.Name, r.Stage, r.Amount, r.Outlet, r.Investors)
			}
			if r.ID != ID(tt.name) {
				t.Errorf("id = %q", r.ID)
			}
		})
	}
}

func TestParseHeadlineRejects(t *testing.T) {
	for _, title := range []string{
		"Kaszek capta US$ 650 milhões para investir em IA na América Latina - Pipeline",
		"Kaszek prepara captação de fundo early stage e tem ainda quase US$ 1 bi para investir - Bloomberg Línea Brasil",
		"Startup de ex-Adyen capta € 1,5 mi para crédito a lojistas - Let's Money",
		"Ex-Warren captam R$ 3 milhões com Domo.VC para colocar IA na operação de vendas - Exame",
		"Startups: Poucos meses após chegar ao Brasil, Wonderful faz série C de US$ 550M - InfoMoney",
		"Pré-Universitário da Seed completa 25 anos e coleciona histórias - Secretaria de Educação",
		"Canastra Eko Resort tem bom desempenho nas vendas de lotes - Revista Hotéis",
		"Gestora XYZ capta R$ 100 milhões para novo fundo de seed - Valor",
	} {
		if r, ok := ParseHeadline(title, DefaultFunds); ok {
			t.Errorf("%q parsed as %+v", title, r)
		}
	}
}

func TestID(t *testing.T) {
	if got := ID("NG.CASH Pagamentos"); got != "ngcashpagamentos" {
		t.Errorf("got %q", got)
	}
	if got := ID("Ação Ágil"); got != "acaoagil" {
		t.Errorf("got %q", got)
	}
}

func TestContainsWord(t *testing.T) {
	if !containsWord("valor capital lidera", "valor capital") || containsWord("nordeste", "norte") || containsWord("canastrahub", "canastra") {
		t.Error("containsWord wrong")
	}
}

func TestSearchFind(t *testing.T) {
	feed := func(items ...string) string {
		return `<?xml version="1.0"?><rss><channel>` + strings.Join(items, "") + `</channel></rss>`
	}
	item := func(title, link, date string) string {
		return `<item><title>` + title + `</title><link>` + link + `</link><pubDate>` + date + `</pubDate><source url="x">Fonte</source></item>`
	}
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		queries = append(queries, q)
		if r.URL.Query().Get("hl") != "pt-BR" {
			t.Errorf("hl = %q", r.URL.Query().Get("hl"))
		}
		switch {
		case strings.HasPrefix(q, `"Kaszek"`):
			w.Write([]byte(feed(
				item("Com Kaszek, Omnichat faz as contas por cheque de R$ 200 milhões - Exame", "https://n/1", "Mon, 18 Aug 2026 10:00:00 GMT"),
				item("Kaszek capta US$ 650 milhões para novo fundo - Pipeline", "https://n/2", "Tue, 02 Dec 2026 10:00:00 GMT"),
			)))
		case strings.HasPrefix(q, `"rodada seed"`):
			w.Write([]byte(feed(
				item("Vereda capta R$ 30 milhões em rodada seed - Startups", "https://n/3", "Mon, 03 Nov 2026 10:00:00 GMT"),
				item("Vereda capta R$ 30M para conectar indústria de insumos - Brasil Inovador", "https://n/4", "Sun, 02 Nov 2026 10:00:00 GMT"),
				item("Wonderful faz série C de US$ 550M - InfoMoney", "https://n/5", "Mon, 03 Nov 2026 10:00:00 GMT"),
				item("Maple raises $5.3M seed round - Unite.AI", "https://n/6", "Tue, 25 Nov 2026 10:00:00 GMT"),
			)))
		case strings.HasPrefix(q, "extra"):
			http.Error(w, "boom", http.StatusInternalServerError)
		default:
			w.Write([]byte(feed()))
		}
	}))
	defer srv.Close()
	c := collectors.NewClient("test")
	c.MaxRetries, c.MinGap = 0, 0
	s := &Search{Client: c, BaseURL: srv.URL, Funds: []string{"Kaszek"}, Days: 30, Queries: []string{"extra"}}
	found, errs := s.Find(context.Background())
	if len(errs) != 1 {
		t.Errorf("errs = %v", errs)
	}
	var names []string
	for _, f := range found {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"Maple", "Vereda", "Omnichat"}) {
		t.Fatalf("names = %v", names)
	}
	v := found[1]
	if v.Stage != StageSeed || v.Amount != "R$ 30 milhões" || v.NewsURL != "https://n/3" || v.Outlet != "Startups" || !v.Brazil ||
		v.RoundAt.Format("2006-01-02") != "2026-11-03" {
		t.Errorf("vereda = %+v", v)
	}
	if found[0].Brazil || !found[2].Brazil || !slices.Equal(found[2].Investors, []string{"Kaszek"}) {
		t.Errorf("found = %+v", found)
	}
	if len(queries) != 7 || !strings.HasSuffix(queries[0], " when:30d") || queries[6] != "extra when:30d" {
		t.Errorf("queries = %q", queries)
	}
}
