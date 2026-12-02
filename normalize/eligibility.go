package normalize

import (
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

var (
	defaultOnce  sync.Once
	defaultDicts *dictionaries.Dicts
)

// defaults returns the embedded dictionaries, loaded once.
func defaults() *dictionaries.Dicts {
	defaultOnce.Do(func() { defaultDicts = dictionaries.MustLoad() })
	return defaultDicts
}

// Eligibility decides whether a job can be done from Brazil, using the
// embedded dictionaries. See EligibilityWith.
func Eligibility(location, description string, remote bool) (model.Eligibility, string) {
	return EligibilityWith(defaults(), location, description, remote)
}

// EligibilityWith decides whether a job can be done from Brazil (plan 11.1)
// and returns the snippet that decided it. Rules, in order:
//
//  1. Brazil explicitly excluded, in location or description: no.
//  2. Strong no in the location ("US only", "Remote (US)"): no.
//  3. Yes in the location ("Brazil", "LATAM", "Americas", "Worldwide"): yes.
//  4. Specific yes in the description ("we hire in LATAM", "UTC-3"): yes.
//  5. Strong no in the description ("must be located in the US"): no. This
//     beats a generic remote.
//  6. Contextual yes in the description ("work from anywhere"): yes.
//  7. Weak no from the location alone ("United States"): no. A yes from the
//     description (rules 4 and 6) wins over it.
//  8. Remote with no region: unknown.
//  9. A non-remote location that matched nothing above: no (on-site).
//
// An empty location with no signal returns unknown with no evidence.
func EligibilityWith(d *dictionaries.Dicts, location, description string, remote bool) (model.Eligibility, string) {
	l := d.Locations
	loc := strings.TrimSpace(location)
	locEvidence := "Location: " + loc

	if loc != "" && find(l.Exclude, nil, loc) >= 0 {
		return model.EligibleNo, locEvidence
	}
	if i := find(l.Exclude, nil, description); i >= 0 {
		return model.EligibleNo, snippet(description, i)
	}
	if loc != "" {
		if find(l.No, nil, loc) >= 0 {
			return model.EligibleNo, locEvidence
		}
		if find(l.Yes, l.NegatingSuffix, loc) >= 0 || find(l.YesLocation, l.NegatingSuffix, loc) >= 0 {
			return model.EligibleYes, locEvidence
		}
	}
	if i := find(l.Yes, l.NegatingSuffix, description); i >= 0 {
		return model.EligibleYes, snippet(description, i)
	}
	if i := find(l.No, nil, description); i >= 0 {
		return model.EligibleNo, snippet(description, i)
	}
	if i := find(l.YesDescription, l.NegatingSuffix, description); i >= 0 {
		return model.EligibleYes, snippet(description, i)
	}
	if loc != "" && find(l.NoLocation, nil, loc) >= 0 {
		return model.EligibleNo, locEvidence
	}
	locRemote := loc != "" && find(l.RemoteWords, nil, loc) >= 0
	switch {
	case locRemote:
		return model.EligibleUnknown, locEvidence
	case remote && loc != "":
		return model.EligibleUnknown, locEvidence + " (remote)"
	case remote:
		return model.EligibleUnknown, "Remote, no region"
	case loc != "":
		return model.EligibleNo, locEvidence + " (on-site)"
	}
	return model.EligibleUnknown, ""
}

// find returns the start of the first match of re in s that is not followed
// by negate, or -1.
func find(re, negate *regexp.Regexp, s string) int {
	if re == nil || s == "" {
		return -1
	}
	for _, m := range re.FindAllStringIndex(s, -1) {
		if negate != nil && negate.MatchString(s[m[1]:]) {
			continue
		}
		return m[0]
	}
	return -1
}

// snippet returns the sentence of s around byte offset i, trimmed to a
// readable length.
func snippet(s string, i int) string {
	const maxLen, ctx = 140, 60
	start := strings.LastIndexByte(s[:i], '\n') + 1
	if k := lastSentenceEnd(s[start:i]); k >= 0 {
		start += k
	}
	end := strings.IndexByte(s[i:], '\n')
	if end < 0 {
		end = len(s)
	} else {
		end += i
	}
	if k := strings.Index(s[i:end], ". "); k >= 0 {
		end = i + k + 1
	}
	if end-start > maxLen {
		lo, hi := max(start, i-ctx), min(end, i+ctx)
		// Move to word boundaries so the snippet does not cut words.
		if lo > start {
			if j := strings.IndexByte(s[lo:i], ' '); j >= 0 {
				lo += j + 1
			}
		}
		if hi < end {
			if j := strings.LastIndexByte(s[i:hi], ' '); j > 0 {
				hi = i + j
			}
		}
		for lo < i && !utf8.RuneStart(s[lo]) {
			lo++
		}
		for hi > i && hi < len(s) && !utf8.RuneStart(s[hi]) {
			hi--
		}
		start, end = lo, hi
	}
	out := strings.TrimSpace(s[start:end])
	out = strings.TrimLeft(out, "-*•· ")
	return strings.Join(strings.Fields(out), " ")
}

// lastSentenceEnd returns the index just after the last ". ", "! " or "? "
// in s, or -1.
func lastSentenceEnd(s string) int {
	k := max(strings.LastIndex(s, ". "), strings.LastIndex(s, "! "), strings.LastIndex(s, "? "))
	if k < 0 {
		return -1
	}
	return k + 2
}
