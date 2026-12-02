package normalize

import (
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Renormalize re-runs the rules on a job already in the store, from the text
// the store keeps: title, location and description. It refreshes family,
// level, eligibility, contract, skills, interview hints and salary; identity,
// dates, tags and the text itself are kept. remote says whether the source
// only lists remote jobs.
//
// The source's structured salary is not stored, so when the text has no
// salary the stored one is kept if it is believable and dropped otherwise
// (an INR range read as USD, an hourly rate read as yearly). The next
// collection of the source restores it from the structured fields.
func (n *Normalizer) Renormalize(j model.Job, remote bool) model.Job {
	raw := model.RawJob{
		Source: j.Source, Title: j.Title, Company: j.Company, CompanySlug: j.CompanyID,
		Location: j.Location, Remote: remote, Description: j.Description,
	}
	fresh := n.Normalize(raw, nil, j.FirstSeen)
	out := j
	out.Family = fresh.Family
	out.Seniority = fresh.Seniority
	out.BrazilEligible = fresh.BrazilEligible
	out.EligibilityEvidence = fresh.EligibilityEvidence
	out.ContractType = fresh.ContractType
	out.SkillsRequired = fresh.SkillsRequired
	out.SkillsNice = fresh.SkillsNice
	out.InterviewHints = fresh.InterviewHints
	if _, ok := ParseDescriptionSalary(j.Description); ok {
		out.Currency = fresh.Currency
		out.SalaryMinUSDYear, out.SalaryMaxUSDYear = fresh.SalaryMinUSDYear, fresh.SalaryMaxUSDYear
	} else if !plausibleUSDYear(j.SalaryMinUSDYear) || !plausibleUSDYear(j.SalaryMaxUSDYear) {
		out.SalaryMinUSDYear, out.SalaryMaxUSDYear = 0, 0
	}
	return out
}
