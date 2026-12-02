package pipeline

import (
	"fmt"
	"slices"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// RecordInterview appends what was asked in an interview round, by track id,
// to app.InterviewLog. Every id must be one of model.LoopTracks; on any
// invalid id nothing is appended.
func RecordInterview(app *model.Application, trackIDs ...string) error {
	var bad []string
	for _, id := range trackIDs {
		if !slices.Contains(model.LoopTracks, id) {
			bad = append(bad, id)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("pipeline: unknown interview tracks %v (valid: %v)", bad, model.LoopTracks)
	}
	app.InterviewLog = append(app.InterviewLog, trackIDs...)
	return nil
}

// CompanyLoopWeights turns the interview logs into loop weights per company:
// for each company, how often each track was asked across all of its
// applications, normalized to sum 1. jobCompany maps job id to company id;
// applications whose job is not in it, or with an empty log, are ignored.
// Companies with no recorded interview are absent from the result. Per
// section 9.1 these weights override the family weights in readiness.
func CompanyLoopWeights(apps []model.Application, jobCompany map[string]string) map[string]map[string]float64 {
	counts := map[string]map[string]int{}
	totals := map[string]int{}
	for _, a := range apps {
		company, ok := jobCompany[a.JobID]
		if !ok || company == "" {
			continue
		}
		for _, t := range a.InterviewLog {
			if !slices.Contains(model.LoopTracks, t) {
				continue
			}
			if counts[company] == nil {
				counts[company] = map[string]int{}
			}
			counts[company][t]++
			totals[company]++
		}
	}
	out := make(map[string]map[string]float64, len(counts))
	for company, byTrack := range counts {
		w := make(map[string]float64, len(byTrack))
		for t, n := range byTrack {
			w[t] = float64(n) / float64(totals[company])
		}
		out[company] = w
	}
	return out
}
