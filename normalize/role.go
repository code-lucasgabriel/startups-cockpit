package normalize

import (
	"regexp"
	"strconv"
)

// Engineering roles are told apart by the title. A title is engineering when
// it names a building role (engineer, developer, SRE...) and is not one of
// the roles that only borrow the word: sales engineer, support engineer,
// account manager, product manager and so on.
var (
	reEngRole = regexp.MustCompile(`(?i)\b(engineer(ing)?|engenheir[oa]|developer|desenvolvedor[a]?|programmer|programador[a]?|sre|devops|devsecops|mlops|swe|sde|architect|arquitet[oa]|member of (the )?technical staff|mts|data scientist|tech lead|technical lead|hacker|coder)\b`)
	reNonEng  = regexp.MustCompile(`(?i)\b(sales|pre[- ]?sales|account|customer|support|success|solutions?|partner|forward[- ]deployed|field|implementation|professional services|consultant|recruit(er|ing)|talent|marketing|designer|counsel|legal|finance|accountant|product manager|program manager|project manager|business development|operations manager|relations|advocate|evangelist|gtm|go[- ]to[- ]market|demo|assistant|compliance|response|data cent(er|re) operations)\b`)
)

// IsEngineeringRole reports whether a job title is a software engineering
// role. It is deliberately strict: a job the person may want but this misses
// still shows up when they include filtered jobs.
func IsEngineeringRole(title string) bool {
	return reEngRole.MatchString(title) && !reNonEng.MatchString(title)
}

// reMinYears finds "5+ years of experience", "at least 3 years", "3-5 years",
// "mínimo de 4 anos de experiência".
var reMinYears = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:\+|\s*[-–]\s*\d{1,2})?\s*(?:years?|yrs?|anos)(?:\s+of)?(?:\s+\w+){0,4}?\s+(?:experience|experiência|experiencia)`)

// MinYears returns the smallest years-of-experience requirement a job
// description states, or 0 when it states none. Numbers above 20 are not a
// requirement ("over 25 years in business").
func MinYears(description string) int {
	least := 0
	for _, m := range reMinYears.FindAllStringSubmatch(description, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil || n == 0 || n > 20 {
			continue
		}
		if least == 0 || n < least {
			least = n
		}
	}
	return least
}
