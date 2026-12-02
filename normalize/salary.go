package normalize

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Salary periods.
const (
	PeriodYear  = "year"
	PeriodMonth = "month"
	PeriodHour  = "hour"
)

// Salary is a compensation range parsed from text. Min == Max for a single
// value.
type Salary struct {
	Min      float64
	Max      float64
	Currency string // ISO code, e.g. USD, BRL, EUR
	Period   string // year | month | hour
}

const (
	curPat = `(?:R\$|US\$|U\$|CA\$|C\$|AU\$|A\$|USD|BRL|EUR|GBP|CAD|AUD|€|£|\$)`
	numPat = `\d{1,3}(?:[.,\s]\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d+)?`
	sepPat = `\s*(?:-|–|—|~)\s*|\s+(?:to|a|até|and|-)\s+`
	perPat = `\s*(?:/\s*|per\s+|an?\s+|ao\s+|por\s+|p/\s*)?(?:` +
		`(?P<year>(?:year|yr|annum|annually|annual|ano|anual|pa)\b|p\.a\.)|` +
		`(?P<month>(?:month|mo|mês|mes|mensal|monthly)\b)|` +
		`(?P<hour>(?:hour|hr|h|hora|hourly)\b))`
)

// reSalary matches "[cur] num [k] [cur] [sep [cur] num [k] [cur]] [period]".
// reMagnitude catches "$50M raised" and "$2 billion": funding, not pay.
var reMagnitude = regexp.MustCompile(`(?i)^\s?(m|mm|b|bn|million|billion|mi|bi|milhões|bilhões)\b`)

var reSalary = regexp.MustCompile(`(?i)` +
	`(?:(?P<c1>` + curPat + `)\s?)?(?P<n1>` + numPat + `)(?:\s?(?P<k1>(?:k|mil)\b))?(?:\s?(?P<c2>` + curPat + `))?` +
	`(?:(?:` + sepPat + `)(?:(?P<c3>` + curPat + `)\s?)?(?P<n2>` + numPat + `)(?:\s?(?P<k2>(?:k|mil)\b))?(?:\s?(?P<c4>` + curPat + `))?)?` +
	`(?P<per>` + perPat + `)?`)

// ParseSalary finds the first salary in text: a single value or a range,
// with currency and period. A match needs a currency marker, or a range
// with a "k" suffix ("120k-150k"), so plain numbers ("5+ years") are not
// salaries. When the period is not written it is inferred from the amount.
func ParseSalary(text string) (Salary, bool) {
	names := reSalary.SubexpNames()
	for _, m := range reSalary.FindAllStringSubmatchIndex(text, -1) {
		g := map[string]string{}
		for i, name := range names {
			if name != "" && m[2*i] >= 0 {
				g[name] = text[m[2*i]:m[2*i+1]]
			}
		}
		cur := firstNonEmpty(g["c1"], g["c2"], g["c3"], g["c4"])
		isRange := g["n2"] != ""
		hasK := g["k1"] != "" || g["k2"] != ""
		if cur == "" && !(isRange && hasK) {
			continue
		}
		// The match must not start inside a word or number ("abc$5", "x12k").
		if m[0] > 0 && isWordByte(text[m[0]-1]) {
			continue
		}
		if magnitudeAfter(text, m, names, "n1", "k1") || magnitudeAfter(text, m, names, "n2", "k2") {
			continue
		}
		lo, ok1 := parseAmount(g["n1"])
		if !ok1 || lo == 0 {
			continue
		}
		hi := lo
		if isRange {
			var ok2 bool
			if hi, ok2 = parseAmount(g["n2"]); !ok2 {
				continue
			}
		}
		k1, k2 := g["k1"] != "", g["k2"] != ""
		if !isRange {
			k2 = k1
		}
		if k1 {
			lo *= 1000
		}
		if k2 {
			hi *= 1000
		}
		// "$120-150k": the k on the max applies to the min too.
		if isRange && k2 && !k1 && lo < 1000 {
			lo *= 1000
		}
		if hi < lo {
			lo, hi = hi, lo
		}
		s := Salary{Min: lo, Max: hi}
		if cur != "" {
			s.Currency = currencyOf[strings.ToUpper(cur)]
		}
		if s.Currency == "" {
			s.Currency = Currency(text)
		}
		if s.Currency == "" {
			s.Currency = "USD"
		}
		switch {
		case g["year"] != "":
			s.Period = PeriodYear
		case g["month"] != "":
			s.Period = PeriodMonth
		case g["hour"] != "":
			s.Period = PeriodHour
		default:
			s.Period = InferPeriod(s.Max, s.Currency)
		}
		return s, true
	}
	return Salary{}, false
}

// InferPeriod guesses the pay period of an amount with no written period.
// Brazilian salaries are usually quoted per month, others per year.
func InferPeriod(amount float64, currency string) string {
	switch {
	case amount < 500:
		return PeriodHour
	case currency == "BRL" && amount < 60000:
		return PeriodMonth
	case currency != "BRL" && amount < 20000:
		return PeriodMonth
	}
	return PeriodYear
}

// parseAmount parses "120,000", "12.000", "12.000,50", "120.5" and "1 200".
// A separator followed by exactly three digits is a thousands separator.
func parseAmount(s string) (float64, bool) {
	s = strings.ReplaceAll(s, " ", "")
	lastDot, lastComma := strings.LastIndexByte(s, '.'), strings.LastIndexByte(s, ',')
	dec := -1
	switch {
	case lastDot >= 0 && lastComma >= 0:
		dec = max(lastDot, lastComma)
	case lastDot >= 0 && len(s)-lastDot-1 != 3:
		dec = lastDot
	case lastComma >= 0 && len(s)-lastComma-1 != 3:
		dec = lastComma
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case i == dec:
			b.WriteByte('.')
		case c >= '0' && c <= '9':
			b.WriteByte(c)
		}
	}
	v, err := strconv.ParseFloat(b.String(), 64)
	return v, err == nil
}

// ToUSDYear converts an amount to USD per year with the config's FX rates
// (units of currency per 1 USD). A year is 12 months or 2080 hours.
func ToUSDYear(amount float64, currency, period string, cfg profile.Config) (int, bool) {
	usd, ok := cfg.ToUSD(amount, strings.ToUpper(currency))
	if !ok {
		return 0, false
	}
	switch period {
	case PeriodYear:
	case PeriodMonth:
		usd *= 12
	case PeriodHour:
		usd *= 2080
	default:
		return 0, false
	}
	return int(math.Round(usd)), true
}

// magnitudeAfter reports whether the number in group num (with no k suffix)
// is followed by a magnitude word such as "M" or "million".
func magnitudeAfter(text string, m []int, names []string, num, k string) bool {
	var end int = -1
	for i, name := range names {
		if name == k && m[2*i] >= 0 {
			return false
		}
		if name == num {
			end = m[2*i+1]
		}
	}
	return end >= 0 && reMagnitude.MatchString(text[end:])
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
