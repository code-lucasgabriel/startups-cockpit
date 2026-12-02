package normalize

import (
	"regexp"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Family detects the job family from the title with the embedded
// dictionaries. See FamilyWith.
func Family(title string) string { return FamilyWith(defaults(), title) }

// FamilyWith detects the job family from the title (plan 11.5). Rules are
// tried in the order of families.yaml, so "Platform Engineer, Data" is
// platform and "SRE, Backend" is infra. Returns one of the model.Family*
// constants, or "" when nothing matches.
func FamilyWith(d *dictionaries.Dicts, title string) string {
	for _, r := range d.Families {
		if r.Re.MatchString(title) {
			return r.Family
		}
	}
	return ""
}

var hintRules = []struct {
	track string
	re    *regexp.Regexp
}{
	{model.TrackLiveCoding, regexp.MustCompile(`(?i)\b(pair[- ]programming|pairing (session|exercise|interview)|live[- ]coding|live coding)\b`)},
	{model.TrackSystemDesign, regexp.MustCompile(`(?i)\b(system|systems|architecture) design (interview|round|session|exercise|discussion|challenge)|\bsystem design\b`)},
	{model.TrackCodeReview, regexp.MustCompile(`(?i)\btake[- ]home\b|\bcode review (exercise|interview|round|session)\b`)},
}

// InterviewHints returns the interview tracks the description mentions:
// "take-home" -> code_review, "pair programming"/"live coding" ->
// live_coding, "system design" -> system_design. Tracks come out in
// model.LoopTracks order, without duplicates.
func InterviewHints(description string) []string {
	var out []string
	for _, r := range hintRules {
		if r.re.MatchString(description) {
			out = append(out, r.track)
		}
	}
	return out
}
