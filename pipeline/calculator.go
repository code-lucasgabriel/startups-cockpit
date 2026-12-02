package pipeline

import (
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// CalculatorDisclaimer is shown with every calculator result. The
// calculator converts currencies and periods only; it is not tax advice.
const CalculatorDisclaimer = "Só conversão, não tributação. Consulte um contador."

// CLTMonthsPerYear is the gross annual multiplier of a CLT monthly salary:
// 12 months + 13º salário + 1/3 de férias (12 + 1 + 1/3 ≈ 13.33). It is a
// gross figure: no INSS, IRRF, FGTS or benefits are considered.
const CLTMonthsPerYear = 12 + 1 + 1.0/3

// brlRate is BRL per 1 USD from the config, 0 if missing or invalid.
func brlRate(cfg profile.Config) float64 {
	r := cfg.FX["BRL"]
	if r <= 0 {
		return 0
	}
	return r
}

// USDMonthToBRLMonth converts a monthly USD amount to BRL with cfg.FX["BRL"].
// Returns 0 when the config has no BRL rate.
func USDMonthToBRLMonth(usd float64, cfg profile.Config) float64 {
	return usd * brlRate(cfg)
}

// BRLMonthToUSDMonth is the inverse of [USDMonthToBRLMonth]. Returns 0 when
// the config has no BRL rate.
func BRLMonthToUSDMonth(brl float64, cfg profile.Config) float64 {
	r := brlRate(cfg)
	if r == 0 {
		return 0
	}
	return brl / r
}

// YearToMonth divides an annual amount by 12.
func YearToMonth(year float64) float64 { return year / 12 }

// MonthToYear multiplies a monthly amount by 12.
func MonthToYear(month float64) float64 { return month * 12 }

// Comparison puts a contractor USD offer and a CLT BRL offer in the same
// units. Gross values only.
type Comparison struct {
	FXBRLPerUSD float64

	ContractorUSDMonth float64
	ContractorUSDYear  float64 // × 12
	ContractorBRLMonth float64
	ContractorBRLYear  float64 // × 12

	CLTBRLMonth float64
	CLTBRLYear  float64 // × CLTMonthsPerYear (13º + 1/3 de férias)
	// CLTBRLMonthEquivalent spreads the CLT gross year over 12 months, to
	// compare with a contractor month.
	CLTBRLMonthEquivalent float64
	CLTUSDYear            float64

	// DiffBRLYear is ContractorBRLYear − CLTBRLYear (positive: contractor
	// pays more gross per year).
	DiffBRLYear float64

	Notes      []string // Portuguese
	Disclaimer string   // always CalculatorDisclaimer
}

// CompareContractorCLT converts a contractor offer (USD/month) and a CLT
// offer (BRL/month) to the same units. CLT annual = monthly ×
// CLTMonthsPerYear, because CLT pays a 13th salary and a vacation bonus;
// contractor annual = monthly × 12. It does not compute taxes,
// contributions or benefits: this is not tax advice, see Disclaimer.
// Without a BRL rate in cfg, BRL/USD conversions are 0 and a note says so.
func CompareContractorCLT(usdMonth float64, cltBRLMonth float64, cfg profile.Config) Comparison {
	rate := brlRate(cfg)
	c := Comparison{
		FXBRLPerUSD:        rate,
		ContractorUSDMonth: usdMonth,
		ContractorUSDYear:  MonthToYear(usdMonth),
		ContractorBRLMonth: USDMonthToBRLMonth(usdMonth, cfg),
		CLTBRLMonth:        cltBRLMonth,
		CLTBRLYear:         cltBRLMonth * CLTMonthsPerYear,
		Disclaimer:         CalculatorDisclaimer,
	}
	c.ContractorBRLYear = MonthToYear(c.ContractorBRLMonth)
	c.CLTBRLMonthEquivalent = YearToMonth(c.CLTBRLYear)
	if rate > 0 {
		c.CLTUSDYear = c.CLTBRLYear / rate
	}
	c.DiffBRLYear = c.ContractorBRLYear - c.CLTBRLYear
	c.Notes = []string{
		"CLT anual bruto = mensal × 13,33 (12 salários + 13º + 1/3 de férias).",
		"Contractor anual bruto = mensal × 12; férias e 13º, se houver, dependem do contrato.",
		"Nenhum imposto, contribuição (INSS, FGTS) ou benefício foi considerado.",
	}
	if rate == 0 {
		c.Notes = append(c.Notes, "Sem câmbio BRL no config (fx.BRL): valores convertidos ficaram em 0.")
	}
	return c
}
