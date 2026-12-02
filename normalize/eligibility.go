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
func Eligibility(title, location, description string, remote bool) (model.Eligibility, string) {
	return EligibilityWith(defaults(), title, location, description, remote)
}

// EligibilityWith decides whether a job can be done from Brazil (plan 11.1)
// and returns the snippet that decided it. It reads three places that say
// where the job is: the location field, place hints in the title ("(USA)",
// "- Brazil", ", EMEA") and location lines in the description
// ("Headquarters: Remote - United States"). Rules, in order:
//
//  1. Brazil excluded anywhere, or a strong no in the location or title
//     ("US only", "Remote (US)"): no.
//  2. A specific yes in the location ("Brazil", "LATAM"): yes. A long list
//     of countries that includes Brazil only counts as a broad yes (rule 7).
//  3. Another country, region or city in the location or title, or in a
//     description location line: no. A generic "we hire globally" in the
//     description does not beat it.
//  4. A specific yes in the title or a description location line: yes.
//  5. A specific yes in the description ("we hire in LATAM", "UTC-3"),
//     unless the location is on-site or hybrid: yes.
//  6. A strong no in the description ("must be located in the US"): no.
//  7. A broad yes ("Worldwide", "Anywhere", "Americas") in the location,
//     title or a description location line: yes.
//  8. A contextual yes in the description ("work from anywhere"), unless the
//     location is on-site or hybrid: yes.
//  9. Remote with no region: unknown.
//  10. A non-remote location that matched nothing above: no (on-site).
//
// An empty location with no signal returns unknown with no evidence.
func EligibilityWith(d *dictionaries.Dicts, title, location, description string, remote bool) (model.Eligibility, string) {
	l := d.Locations
	loc := strings.TrimSpace(location)
	locEvidence := "Location: " + loc
	hintList := titleHints(title)
	hints := strings.Join(hintList, "; ")
	titleEvidence := "Title: " + strings.TrimSpace(title)
	lines := locationLines(description)
	longList := strings.Count(loc, ",") >= 10
	// An on-site or hybrid job needs Brazil itself: "Latin America Only" with
	// "Hybrid" in the title is an office in another Latin American country.
	onsite := find(l.OnsiteWords, nil, loc) >= 0 || find(l.OnsiteWords, nil, hints) >= 0
	specificYes := func(s string) bool {
		i, m := findMatch(l.Yes, l.NegatingSuffix, s)
		return i >= 0 && !(onsite && reRegion.MatchString(m))
	}

	// 1. Explicit exclusions and strong noes in the location or title.
	if find(l.Exclude, nil, loc) >= 0 {
		return model.EligibleNo, locEvidence
	}
	if find(l.Exclude, nil, title) >= 0 {
		return model.EligibleNo, titleEvidence
	}
	if i := find(l.Exclude, nil, description); i >= 0 {
		return model.EligibleNo, snippet(description, i)
	}
	if find(l.No, nil, loc) >= 0 {
		return model.EligibleNo, locEvidence
	}
	if find(l.No, nil, hints) >= 0 {
		return model.EligibleNo, titleEvidence
	}
	// 2. A specific yes in the location.
	if !longList && specificYes(loc) {
		return model.EligibleYes, locEvidence
	}
	// 3. Another place named in the location, title or a location line.
	// "Americas & Europe" is a union that includes Brazil, so a location that
	// names the Americas goes on to the description and the broad yes.
	// "NYC or Remote" offers remote with no region as an alternative, so the
	// city does not rule Brazil out either.
	if !longList && !reAmericas.MatchString(loc) && !openRemote(l, loc) && find(l.NoLocation, nil, loc) >= 0 {
		return model.EligibleNo, locEvidence
	}
	if find(l.NoLocation, nil, hints) >= 0 {
		return model.EligibleNo, titleEvidence
	}
	for _, ln := range lines {
		if find(l.Yes, l.NegatingSuffix, ln.text) >= 0 {
			continue
		}
		if find(l.No, nil, ln.text) >= 0 || find(l.NoLocation, nil, ln.text) >= 0 {
			return model.EligibleNo, snippet(description, ln.at)
		}
	}
	// 4. A specific yes in the title or a location line.
	if specificYes(hints) {
		return model.EligibleYes, titleEvidence
	}
	for _, ln := range lines {
		if specificYes(ln.text) {
			return model.EligibleYes, snippet(description, ln.at)
		}
	}
	// 5. A specific yes in the description.
	if !onsite {
		if i := find(l.Yes, l.NegatingSuffix, description); i >= 0 {
			return model.EligibleYes, snippet(description, i)
		}
	}
	// 6. A strong no in the description.
	if i := find(l.No, nil, description); i >= 0 {
		return model.EligibleNo, snippet(description, i)
	}
	// 7. A broad yes in the location, title or a location line.
	if find(l.YesLocation, l.NegatingSuffix, loc) >= 0 || longList && find(l.Yes, l.NegatingSuffix, loc) >= 0 {
		return model.EligibleYes, locEvidence
	}
	for _, h := range hintList {
		// Only a short qualifier is a place: "(AMER)", "Remote, Global", not
		// "Global Head of Trust & Safety".
		if len(strings.Fields(h)) <= 2 && find(l.YesLocation, l.NegatingSuffix, h) >= 0 {
			return model.EligibleYes, titleEvidence
		}
	}
	for _, ln := range lines {
		if find(l.YesLocation, l.NegatingSuffix, ln.text) >= 0 {
			return model.EligibleYes, snippet(description, ln.at)
		}
	}
	// 8. A contextual yes in the description.
	if !onsite {
		if i := find(l.YesDescription, l.NegatingSuffix, description); i >= 0 {
			return model.EligibleYes, snippet(description, i)
		}
	}
	locRemote := loc != "" && find(l.RemoteWords, nil, loc) >= 0
	switch {
	case onsite:
		return model.EligibleNo, locEvidence + " (on-site)"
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

// reTitleSep splits a title into the role and its qualifiers: "Software
// Engineer Intern (USA)", "Backend Engineer - Remote, US", "Account
// Executive | LATAM". A dash only separates when a space is next to it, so
// "Mid-Market" and "Full-Stack" stay whole.
var reTitleSep = regexp.MustCompile(`\s*[()\[\],|/]\s*|\s+[-–—:]\s*|[-–—]\s+`)

// reLocSep splits a location into alternatives: "NYC OR REMOTE",
// "Athens, Greece / REMOTE", "Distributed; Hybrid".
var reLocSep = regexp.MustCompile(`(?i)\s+or\s+|[/;]`)

// openRemote reports whether one of the location's alternatives is remote
// with no place attached.
func openRemote(l dictionaries.Locations, loc string) bool {
	for _, seg := range reLocSep.Split(loc, -1) {
		if find(l.RemoteWords, nil, seg) >= 0 && find(l.NoLocation, nil, seg) < 0 && find(l.OnsiteWords, nil, seg) < 0 {
			return true
		}
	}
	return false
}

// reAmericas matches a region that includes Brazil.
var reAmericas = regexp.MustCompile(`(?i)\b(americas|amer)\b`)

// titleHints returns the qualifiers of a title, the parts after the role
// itself. The role is left out so "US Bank Engineer" or "Head of EMEA Sales"
// are not read as places.
func titleHints(title string) []string {
	parts := reTitleSep.Split(strings.TrimSpace(title), -1)
	var out []string
	for _, p := range parts[min(1, len(parts)):] {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// reLocationLine finds the lines of a description that state where the job
// or the company is: "Headquarters: Remote - US", "Location: Remote - India",
// "Available Locations: Austin, TX".
var reLocationLine = regexp.MustCompile(`(?im)^[\s*•·-]*(?:headquarters|hq|(?:available |office |position |work |job )?locations?(?: & workplace)?|based in)(?:\s*:|[ \t]+[-–][ \t]+)[ \t]*(\S[^\n]*)$`)

type locationLine struct {
	text string
	at   int // byte offset of the line in the description
}

// locationLines returns the first few location lines of a description.
func locationLines(description string) []locationLine {
	var out []locationLine
	for _, m := range reLocationLine.FindAllStringSubmatchIndex(description, 3) {
		out = append(out, locationLine{text: description[m[2]:m[3]], at: m[2]})
	}
	return out
}

// find returns the start of the first match of re in s that is not followed
// by negate, or -1.
func find(re, negate *regexp.Regexp, s string) int {
	i, _ := findMatch(re, negate, s)
	return i
}

// findMatch is find that also returns the matched text.
func findMatch(re, negate *regexp.Regexp, s string) (int, string) {
	if re == nil || s == "" {
		return -1, ""
	}
	for _, m := range re.FindAllStringIndex(s, -1) {
		if negate != nil && negate.MatchString(s[m[1]:]) {
			continue
		}
		return m[0], s[m[0]:m[1]]
	}
	return -1, ""
}

// reRegion matches a yes that names a region around Brazil rather than
// Brazil itself.
var reRegion = regexp.MustCompile(`(?i)\b(latam|latin america|south america|americas)\b`)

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
