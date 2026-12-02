package score

import (
	"math"
	"slices"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// hintBoost is added to each loop track the job hints at, before the
// weights are renormalized.
const hintBoost = 0.15

// Loop weight rows from section 9.1.
var (
	rowPlatform = loopRow(0.25, 0.35, 0.10, 0.15, 0.15)
	rowBackend  = loopRow(0.35, 0.25, 0.10, 0.15, 0.15)
	rowFrontend = loopRow(0.35, 0.15, 0.20, 0.15, 0.15)
	rowData     = loopRow(0.30, 0.25, 0.15, 0.15, 0.15)
	rowWeb3     = loopRow(0.30, 0.30, 0.10, 0.15, 0.15)
	rowJunior   = loopRow(0.45, 0.10, 0.10, 0.20, 0.15)
)

func loopRow(live, design, review, screen, english float64) map[string]float64 {
	return map[string]float64{
		model.TrackLiveCoding:   live,
		model.TrackSystemDesign: design,
		model.TrackCodeReview:   review,
		model.TrackScreenings:   screen,
		model.TrackEnglish:      english,
	}
}

// familyRow picks the 9.1 row. Intern and junior jobs use the
// "estágio/júnior" row whatever the family; platform, infra and devtools
// share a row; mobile and unknown families fall back to backend.
func familyRow(job model.Job) map[string]float64 {
	if job.Seniority == model.SeniorityIntern || job.Seniority == model.SeniorityJunior {
		return rowJunior
	}
	switch job.Family {
	case model.FamilyPlatform, model.FamilyInfra, model.FamilyDevtools:
		return rowPlatform
	case model.FamilyFrontend:
		return rowFrontend
	case model.FamilyData:
		return rowData
	case model.FamilyWeb3:
		return rowWeb3
	}
	return rowBackend
}

// LoopWeights returns the interview loop weights for a job, keyed by the
// track ids in model.LoopTracks and summing to 1.
//
// Precedence: company weights (what that company actually asked, from the
// pipeline) override everything when they hold any positive weight for a
// loop track; they are normalized to sum 1 and other keys are ignored.
// Otherwise the family row is used and, if job.InterviewHints name loop
// tracks, each hinted track gets +0.15 before renormalizing.
func LoopWeights(job model.Job, company map[string]float64) map[string]float64 {
	if w := normalizeWeights(company); w != nil {
		return w
	}
	w := make(map[string]float64, len(model.LoopTracks))
	for k, v := range familyRow(job) {
		w[k] = v
	}
	hinted := false
	for _, t := range model.LoopTracks {
		if slices.Contains(job.InterviewHints, t) {
			w[t] += hintBoost
			hinted = true
		}
	}
	if hinted {
		return normalizeWeights(w)
	}
	return w
}

// normalizeWeights keeps the loop tracks with positive weight and scales them to
// sum 1. It returns nil when nothing positive is left.
func normalizeWeights(in map[string]float64) map[string]float64 {
	var sum float64
	for _, t := range model.LoopTracks {
		if v := in[t]; v > 0 {
			sum += v
		}
	}
	if sum <= 0 {
		return nil
	}
	out := make(map[string]float64, len(model.LoopTracks))
	for _, t := range model.LoopTracks {
		out[t] = max(in[t], 0) / sum
	}
	return out
}

// Readiness implements 9.2:
//
//	readiness = round(100 · Σ weight · progress)
//	biggest gap = argmax weight · (1 − progress)
//
// Progress is clamped to 0-1 and a missing track counts as 0. Ties for the
// biggest gap go to the earliest track in model.LoopTracks. When every gap
// is zero (fully ready), biggestGap is "".
func Readiness(job model.Job, progress map[string]float64, company map[string]float64) (readiness int, biggestGap string) {
	w := LoopWeights(job, company)
	var total, best float64
	for _, t := range model.LoopTracks {
		pr := progress[t]
		if math.IsNaN(pr) {
			pr = 0
		}
		pr = min(max(pr, 0), 1)
		total += w[t] * pr
		if gap := w[t] * (1 - pr); gap > best+1e-12 {
			best, biggestGap = gap, t
		}
	}
	return int(math.Round(100 * total)), biggestGap
}

// Evaluate scores a job end to end: fit and hard filters, readiness, the
// biggest gap and the decision (see Decide: it uses the fit and the
// filters, never readiness). A job that fails a hard filter is always
// DecisionIgnore, whatever its numbers: it is out of the feed.
func Evaluate(job model.Job, p *profile.Profile, cfg profile.Config, progress map[string]float64, company map[string]float64) model.Score {
	s := Fit(job, p, cfg)
	s.Readiness, s.BiggestGap = Readiness(job, progress, company)
	s.Decision = Decide(s, cfg.Decision)
	return s
}
