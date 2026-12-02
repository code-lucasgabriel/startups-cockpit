package normalize

import (
	"regexp"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

var (
	reIntern = regexp.MustCompile(`(?i)\b(intern|internship|est[áa]gio|estagi[áa]ri[oa]|co-?op)\b`)
	reStaff  = regexp.MustCompile(`(?i)\b(staff|principal|lead|architect|head|director|vp|vice president|distinguished|fellow|engineering manager|manager,? (software )?engineering)\b`)
	reSenior = regexp.MustCompile(`(?i)(\bsenior\b|\bsr\b\.?|\bs[êe]nior\b|\bmid[- ]senior\b)`)
	reMid    = regexp.MustCompile(`(?i)\b(mid|mid[- ]level|intermediate|pleno)\b`)
	reJunior = regexp.MustCompile(`(?i)(\bjunior\b|\bj[úu]nior\b|\bjr\b\.?|\bentry[- ]level\b|\bentry\b|\bnew grad(uate)?\b|\bassociate\b|\btrainee\b)`)
	// Roman numerals are case-sensitive and only count at the end of the
	// title, or right before a separator such as ", Backend" or "(Remote)".
	reRoman = regexp.MustCompile(`\s(I|II|III|IV|V)\s*(?:$|[,(|/–—-])`)
)

// Seniority detects the level from a job title (plan 11.2). Intern wins over
// everything; otherwise the highest level found wins, so "Senior Staff
// Engineer" is staff and "Senior Tech Lead" is staff (lead is staff+). An
// undetected level returns "".
func Seniority(title string) model.Seniority {
	if reIntern.MatchString(title) {
		return model.SeniorityIntern
	}
	if reStaff.MatchString(title) {
		return model.SeniorityStaff
	}
	roman := ""
	if m := reRoman.FindStringSubmatch(title); m != nil {
		roman = m[1]
	}
	switch {
	case roman == "IV" || roman == "V":
		return model.SeniorityStaff
	case reSenior.MatchString(title) || roman == "III":
		return model.SenioritySenior
	case reMid.MatchString(title) || roman == "II":
		return model.SeniorityMid
	case reJunior.MatchString(title) || roman == "I":
		return model.SeniorityJunior
	}
	return ""
}
