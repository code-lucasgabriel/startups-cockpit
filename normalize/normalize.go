// Package normalize turns a collector's model.RawJob into a model.Job using
// only rules and dictionaries (plan sections 4.2 and 11): no AI and no
// network. Every rule is a plain function so it can be table-tested.
package normalize

import (
	"strings"
	"time"
	"unicode"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Normalizer applies every rule to a RawJob. It is safe for concurrent use.
type Normalizer struct {
	dicts *dictionaries.Dicts
	cfg   profile.Config
}

// New returns a Normalizer. A nil d uses the embedded dictionaries; cfg
// provides the FX rates used to convert salaries to USD per year.
func New(d *dictionaries.Dicts, cfg profile.Config) *Normalizer {
	if d == nil {
		d = defaults()
	}
	return &Normalizer{dicts: d, cfg: cfg}
}

// Normalize builds a Job from raw. company may be nil. now is used for both
// FirstSeen and LastSeen; the store keeps the original FirstSeen on update.
func (n *Normalizer) Normalize(raw model.RawJob, company *model.Company, now time.Time) model.Job {
	slug := raw.CompanySlug
	if slug == "" && company != nil {
		slug = company.ID
	}
	if slug == "" {
		slug = Slugify(raw.Company)
	}
	name := raw.Company
	if name == "" && company != nil {
		name = company.Name
	}

	elig, evidence := EligibilityWith(n.dicts, raw.Location, raw.Description, raw.Remote)
	payText := raw.SalaryText + "\n" + raw.Description
	required, nice := ExtractSkills(raw.Title+"\n"+raw.Description, n.dicts)

	job := model.Job{
		ID:                  raw.Source + ":" + slug + ":" + raw.ExternalID,
		CompanyID:           slug,
		Company:             name,
		Title:               raw.Title,
		URL:                 raw.URL,
		Location:            raw.Location,
		Family:              FamilyWith(n.dicts, raw.Title),
		Seniority:           Seniority(raw.Title),
		BrazilEligible:      elig,
		EligibilityEvidence: evidence,
		ContractType:        Contract(raw.Title + "\n" + raw.Location + "\n" + payText),
		Currency:            Currency(payText),
		SkillsRequired:      required,
		SkillsNice:          nice,
		Tags:                Tags(raw, company, raw.Description),
		InterviewHints:      InterviewHints(raw.Description),
		Description:         raw.Description,
		FirstSeen:           now,
		LastSeen:            now,
		Source:              raw.Source,
	}
	if s, ok := n.salary(raw); ok {
		job.Currency = s.Currency
		if v, ok := ToUSDYear(s.Min, s.Currency, s.Period, n.cfg); ok {
			job.SalaryMinUSDYear = v
		}
		if v, ok := ToUSDYear(s.Max, s.Currency, s.Period, n.cfg); ok {
			job.SalaryMaxUSDYear = v
		}
	}
	return job
}

// salary prefers the source's structured fields, then SalaryText, then the
// description.
func (n *Normalizer) salary(raw model.RawJob) (Salary, bool) {
	if raw.SalaryMin > 0 || raw.SalaryMax > 0 {
		s := Salary{Min: raw.SalaryMin, Max: raw.SalaryMax}
		if s.Min == 0 {
			s.Min = s.Max
		}
		if s.Max == 0 {
			s.Max = s.Min
		}
		s.Currency = strings.ToUpper(strings.TrimSpace(raw.SalaryCurr))
		if s.Currency == "" {
			s.Currency = Currency(raw.SalaryText + "\n" + raw.Description)
		}
		if s.Currency == "" {
			s.Currency = "USD"
		}
		s.Period = normalizePeriod(raw.SalaryPeriod)
		if s.Period == "" {
			s.Period = InferPeriod(s.Max, s.Currency)
		}
		return s, true
	}
	if s, ok := ParseSalary(raw.SalaryText); ok {
		return s, true
	}
	return ParseSalary(raw.Description)
}

// normalizePeriod maps source spellings ("YEAR", "annual", "monthly",
// "HOURLY") to year | month | hour, or "" when unknown.
func normalizePeriod(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "year", "yearly", "annual", "annually", "yr", "y":
		return PeriodYear
	case "month", "monthly", "mo", "m":
		return PeriodMonth
	case "hour", "hourly", "hr", "h":
		return PeriodHour
	}
	return ""
}

// Slugify makes a lowercase, dash-separated id from a company name:
// "Acme Labs, Inc." -> "acme-labs-inc". Non-ASCII letters are folded to
// ASCII where common ("São" -> "sao") and dropped otherwise.
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if f, ok := fold[r]; ok {
			r = f
		}
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	return b.String()
}

var fold = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ç': 'c', 'ñ': 'n',
}
