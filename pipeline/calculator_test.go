package pipeline

import (
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func cfgBRL(rate float64) profile.Config {
	c := profile.DefaultConfig()
	c.FX = map[string]float64{"USD": 1, "BRL": rate}
	return c
}

func TestConversions(t *testing.T) {
	cfg := cfgBRL(5)
	tests := []struct {
		name string
		got  float64
		want float64
	}{
		{"usd→brl", USDMonthToBRLMonth(4000, cfg), 20000},
		{"brl→usd", BRLMonthToUSDMonth(20000, cfg), 4000},
		{"usd→brl no rate", USDMonthToBRLMonth(4000, profile.Config{}), 0},
		{"brl→usd no rate", BRLMonthToUSDMonth(20000, profile.Config{}), 0},
		{"brl→usd negative rate", BRLMonthToUSDMonth(20000, cfgBRL(-1)), 0},
		{"year→month", YearToMonth(120000), 10000},
		{"month→year", MonthToYear(10000), 120000},
		{"round trip", BRLMonthToUSDMonth(USDMonthToBRLMonth(3333, cfgBRL(5.37)), cfgBRL(5.37)), 3333},
	}
	for _, tt := range tests {
		if !approx(tt.got, tt.want) {
			t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
		}
	}
}

func TestCompareContractorCLT(t *testing.T) {
	c := CompareContractorCLT(4000, 15000, cfgBRL(5))
	checks := []struct {
		name      string
		got, want float64
	}{
		{"fx", c.FXBRLPerUSD, 5},
		{"contractor usd month", c.ContractorUSDMonth, 4000},
		{"contractor usd year", c.ContractorUSDYear, 48000},
		{"contractor brl month", c.ContractorBRLMonth, 20000},
		{"contractor brl year", c.ContractorBRLYear, 240000},
		{"clt brl month", c.CLTBRLMonth, 15000},
		{"clt brl year (×13.33)", c.CLTBRLYear, 200000},
		{"clt month equivalent", c.CLTBRLMonthEquivalent, 200000.0 / 12},
		{"clt usd year", c.CLTUSDYear, 40000},
		{"diff", c.DiffBRLYear, 40000},
	}
	for _, ch := range checks {
		if !approx(ch.got, ch.want) {
			t.Errorf("%s = %v, want %v", ch.name, ch.got, ch.want)
		}
	}
	if c.Disclaimer != "Só conversão, não tributação. Consulte um contador." {
		t.Errorf("disclaimer %q", c.Disclaimer)
	}
	if len(c.Notes) != 3 || !strings.Contains(c.Notes[0], "13º") {
		t.Errorf("notes %v", c.Notes)
	}
}

func TestCompareContractorCLTNoRate(t *testing.T) {
	c := CompareContractorCLT(4000, 15000, profile.Config{})
	if c.ContractorBRLYear != 0 || c.CLTUSDYear != 0 || !approx(c.CLTBRLYear, 200000) {
		t.Errorf("%+v", c)
	}
	if last := c.Notes[len(c.Notes)-1]; !strings.Contains(last, "fx.BRL") {
		t.Errorf("missing no-rate note: %v", c.Notes)
	}
}

func TestContractChecklist(t *testing.T) {
	items := ContractChecklist()
	wantIDs := []string{"moeda", "pagamento", "rescisao", "propriedade_intelectual", "exclusividade", "ferias", "equipamento", "profissional"}
	if len(items) != len(wantIDs) {
		t.Fatalf("items = %d", len(items))
	}
	for i, id := range wantIDs {
		if items[i].ID != id || items[i].Title == "" || items[i].Question == "" {
			t.Errorf("item %d = %+v, want id %s", i, items[i], id)
		}
	}
	if last := items[len(items)-1].Question; !strings.Contains(last, "advogado") || !strings.Contains(last, "contador") {
		t.Errorf("last item %q", last)
	}
}
