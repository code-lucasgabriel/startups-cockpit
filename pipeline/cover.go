package pipeline

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// CoverVars are the values of the cover letter placeholders (section 4.8,
// level 2): {company}, {role}, {top_skills} and {why_company}.
type CoverVars struct {
	Company    string
	Role       string
	TopSkills  []string // rendered as "a, b and c"
	WhyCompany string
}

// Default cover letter templates (English, since most target companies
// hire in English). Each uses all four placeholders.
const (
	// CoverLetterShort fits a form field or an email body.
	CoverLetterShort = `Hi {company} team,

I'm applying for the {role} position. My strongest skills for this role are {top_skills}, and I'd like to bring them to {company} because {why_company}.

Thanks for your time. I'm happy to share more about my work.`

	// CoverLetterStandard is a classic three-paragraph letter.
	CoverLetterStandard = `Dear {company} hiring team,

I'm writing to apply for the {role} role. I'm a developer based in Brazil, working remotely and comfortable overlapping with US and European hours.

My background lines up with what you're looking for: I work mostly with {top_skills}, and I've used them to ship and run production systems end to end.

What draws me to {company} is that {why_company}. I'd love to talk about how I can help the team.

Best regards,`

	// CoverLetterImpact leads with why the company, then the fit.
	CoverLetterImpact = `Hello {company} team,

What excites me about {company} is that {why_company}. That's the main reason I'm applying for the {role} position.

I'd bring hands-on experience with {top_skills}, a habit of owning problems from design to production, and clear async communication across time zones.

Looking forward to hearing from you.`
)

// DefaultCoverLetters lists the default templates by name.
var DefaultCoverLetters = map[string]string{
	"short":    CoverLetterShort,
	"standard": CoverLetterStandard,
	"impact":   CoverLetterImpact,
}

var placeholderRE = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// RenderCoverLetter fills tmpl with vars. Every placeholder must be one of
// {company}, {role}, {top_skills}, {why_company}: unknown placeholders are
// an error that lists them all. Every known placeholder used by tmpl must
// have a non-empty value, or the error lists the missing ones. Text inside
// braces that is not a simple identifier (e.g. "{ }") is left alone.
func RenderCoverLetter(tmpl string, vars CoverVars) (string, error) {
	values := map[string]string{
		"company":     strings.TrimSpace(vars.Company),
		"role":        strings.TrimSpace(vars.Role),
		"top_skills":  joinSkills(vars.TopSkills),
		"why_company": strings.TrimSpace(vars.WhyCompany),
	}
	var unknown, missing []string
	for _, m := range placeholderRE.FindAllStringSubmatch(tmpl, -1) {
		name := m[1]
		v, known := values[name]
		switch {
		case !known:
			if !slices.Contains(unknown, name) {
				unknown = append(unknown, name)
			}
		case v == "":
			if !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
		}
	}
	if len(unknown) > 0 {
		return "", fmt.Errorf("pipeline: cover letter has unknown placeholders %s", braced(unknown))
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("pipeline: cover letter is missing values for %s", braced(missing))
	}
	return placeholderRE.ReplaceAllStringFunc(tmpl, func(s string) string {
		return values[s[1:len(s)-1]]
	}), nil
}

func braced(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "{" + n + "}"
	}
	return strings.Join(out, ", ")
}

// joinSkills renders ["a"] as "a", ["a","b"] as "a and b" and longer lists
// as "a, b and c". Blank entries are dropped.
func joinSkills(skills []string) string {
	var s []string
	for _, v := range skills {
		if v = strings.TrimSpace(v); v != "" {
			s = append(s, v)
		}
	}
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// TopSkills returns up to n of the job's required skills the user is
// strongest in: level descending, then name ascending. Skills the user has
// at level 0 are left out. If the job lists no required skills, its
// nice-to-have skills are used. n <= 0 means no limit.
func TopSkills(job model.Job, p *profile.Profile, n int) []string {
	if p == nil {
		return nil
	}
	pool := job.SkillsRequired
	if len(pool) == 0 {
		pool = job.SkillsNice
	}
	var out []string
	for _, s := range pool {
		if p.SkillLevel(s) > 0 && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if d := p.SkillLevel(b) - p.SkillLevel(a); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}
