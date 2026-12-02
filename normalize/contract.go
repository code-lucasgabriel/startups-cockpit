package normalize

import (
	"regexp"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// contractRules are tried in priority order (plan 11.3). PJ and CLT are
// case-sensitive uppercase tokens so "pj" in a URL or "clt" inside a word is
// not a false positive. "B2B" alone is a business model ("B2B SaaS"), so it
// only counts next to "contract".
var contractRules = []struct {
	contract string
	re       *regexp.Regexp
}{
	{model.ContractContractor, regexp.MustCompile(`(?i)\b(independent contractors?|contractors?|contractor role|freelance(r)?|1099|contract[- ]to[- ]hire|contract (role|position|basis|engagement)|(hourly|freelance|independent) contract)\b|(?i:\bB2B\s+(contract|agreement|basis))|(?i:\b(contract|agreement)\s+B2B\b)`)},
	{model.ContractEOR, regexp.MustCompile(`(?i)\b(deel|oyster( hr)?|remote\.com|rippling|papaya( global)?|employer of record|eor)\b`)},
	{model.ContractPJ, regexp.MustCompile(`\bPJ\b|(?i:\bpessoa jur[íi]dica\b)`)},
	{model.ContractCLT, regexp.MustCompile(`\bCLT\b`)},
}

// Contract detects the contract type from free text. When several appear,
// the first in plan order wins: contractor, eor, pj, clt. Returns "" when
// nothing matches.
func Contract(text string) string {
	for _, r := range contractRules {
		if r.re.MatchString(text) {
			return r.contract
		}
	}
	return ""
}

// currencyMarkers are searched together; the earliest marker in the text
// wins. Order inside the alternation matters only for markers that start at
// the same position ("US$" before "$").
var reCurrency = regexp.MustCompile(`R\$|US\$|U\$|CA\$|C\$|AU\$|A\$|\bUSD\b|\bBRL\b|\bEUR\b|\bGBP\b|\bCAD\b|\bAUD\b|(?i:\breais\b)|€|£|\$`)

var currencyOf = map[string]string{
	"R$": "BRL", "BRL": "BRL",
	"US$": "USD", "U$": "USD", "USD": "USD", "$": "USD",
	"EUR": "EUR", "€": "EUR",
	"GBP": "GBP", "£": "GBP",
	"CA$": "CAD", "C$": "CAD", "CAD": "CAD",
	"AU$": "AUD", "A$": "AUD", "AUD": "AUD",
	"₹": "INR",
}

// hasBRL reports whether text mentions reais.
var reHasBRL = regexp.MustCompile(`R\$|\bBRL\b|(?i:\breais\b)`)

// Currency detects the pay currency from free text: the earliest currency
// marker wins. A bare "$" counts as USD only when the text has no "R$" (plan
// 11.3). Returns "" when nothing matches.
func Currency(text string) string {
	brl := reHasBRL.MatchString(text)
	for _, m := range reCurrency.FindAllString(text, -1) {
		if m == "$" && brl {
			continue
		}
		if c, ok := currencyOf[m]; ok {
			return c
		}
		return "BRL" // "reais", any case
	}
	return ""
}
