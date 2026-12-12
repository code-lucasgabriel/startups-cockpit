package tracks

import "github.com/code-lucasgabriel/startups-cockpit/model"

// Rule thresholds. Progress moves on results, not on checkboxes (P3).
const (
	// MinPassingScore is the lowest self-score (1-5 rubric) that counts for
	// system design, STAR stories and screenings.
	MinPassingScore = 3
	// SystemDesignMaxMinutes is the time box of a written design.
	SystemDesignMaxMinutes = 45
	// EnglishMinMinutes is the length of the daily English session.
	EnglishMinMinutes = 15
)

// TargetMinutes is the time box of a live coding problem by difficulty.
// An unknown difficulty gets the medium time box.
func TargetMinutes(difficulty string) int {
	switch difficulty {
	case DifficultyEasy:
		return 15
	case DifficultyHard:
		return 45
	default:
		return 30
	}
}

// Counts reports whether e is evidence that counts for item in track t.
// Evidence recorded for another track or another item never counts.
//
// Rules by track:
//   - live_coding: 0 < Minutes <= target time (Easy 15 / Medium 30 / Hard 45),
//     or a solve imported from a practice platform (Source set). Imports
//     carry no time, but an accepted solution on the real judge is a result,
//     and spaced review still decays the ones not practiced again.
//   - system_design: SelfScore >= 3 and Minutes <= 45. Minutes == 0 means
//     the session was not timed and is accepted: the rubric score is the
//     result that matters, and rejecting untimed designs would hide real
//     practice. A recorded time over the box does not count.
//   - star, screenings: a Link (the recording) and SelfScore >= 3.
//   - positioning, negotiation: a Link to the artifact.
//   - code_review: a Note (the written comments) or a Link.
//   - english: Minutes >= 15 or a Link (the recording), plus a SelfScore 1-5.
//
// Self-scores outside 1-5 never count.
func Counts(t *Track, item Item, e model.Evidence) bool {
	if t == nil || e.TrackID != t.ID || e.ItemID != item.ID {
		return false
	}
	validScore := e.SelfScore >= 1 && e.SelfScore <= 5
	passing := validScore && e.SelfScore >= MinPassingScore
	switch t.ID {
	case model.TrackLiveCoding:
		return e.Source != "" || e.Minutes > 0 && e.Minutes <= TargetMinutes(item.Difficulty)
	case model.TrackSystemDesign:
		return passing && e.Minutes >= 0 && e.Minutes <= SystemDesignMaxMinutes
	case model.TrackSTAR, model.TrackScreenings:
		return passing && e.Link != ""
	case model.TrackPositioning, model.TrackNegotiation:
		return e.Link != ""
	case model.TrackCodeReview:
		return e.Note != "" || e.Link != ""
	case model.TrackEnglish:
		return validScore && (e.Minutes >= EnglishMinMinutes || e.Link != "")
	default:
		return false
	}
}
