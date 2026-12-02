package pipeline

import (
	"fmt"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// kitTopSkills is how many matching skills the application kit lists.
const kitTopSkills = 5

// ApplicationKit returns copy-ready plain text for applying to job (section
// 4.8, level 1): the job and its direct link, a short summary of the role
// and of the user's matching skills, and the user's links (e.g. linkedin,
// github, cv), sorted by name. Empty links are skipped. Labels are in
// English since the text goes into application forms.
func ApplicationKit(job model.Job, p *profile.Profile, links map[string]string) string {
	var b strings.Builder

	title := job.Title
	if job.Company != "" {
		title += " at " + job.Company
	}
	fmt.Fprintln(&b, title)
	if job.URL != "" {
		fmt.Fprintln(&b, job.URL)
	}

	var facts []string
	if job.Seniority != "" {
		facts = append(facts, "Seniority: "+string(job.Seniority))
	}
	if job.Family != "" {
		facts = append(facts, "Area: "+job.Family)
	}
	if job.ContractType != "" {
		facts = append(facts, "Contract: "+job.ContractType)
	}
	if job.Location != "" {
		facts = append(facts, "Location: "+job.Location)
	}
	if lo, hi := job.SalaryMinUSDYear, job.SalaryMaxUSDYear; lo > 0 || hi > 0 {
		facts = append(facts, "Salary: "+salaryRange(lo, hi))
	}
	skills := TopSkills(job, p, kitTopSkills)
	if len(skills) > 0 {
		facts = append(facts, "My matching skills: "+strings.Join(skills, ", "))
	}
	if len(facts) > 0 {
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "Summary")
		for _, f := range facts {
			fmt.Fprintln(&b, "- "+f)
		}
	}

	names := make([]string, 0, len(links))
	for k, v := range links {
		if strings.TrimSpace(v) != "" {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	if len(names) > 0 {
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "Links")
		for _, k := range names {
			fmt.Fprintf(&b, "- %s: %s\n", k, strings.TrimSpace(links[k]))
		}
	}
	return b.String()
}

func salaryRange(lo, hi int) string {
	switch {
	case lo > 0 && hi > 0:
		return fmt.Sprintf("USD %d–%d/year", lo, hi)
	case lo > 0:
		return fmt.Sprintf("from USD %d/year", lo)
	}
	return fmt.Sprintf("up to USD %d/year", hi)
}
