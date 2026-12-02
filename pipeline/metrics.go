package pipeline

import (
	"slices"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// progression is the forward path of the diagram. Reaching a stage implies
// having passed every stage before it.
var progression = []string{
	model.StateNew,
	model.StateSaved,
	model.StateApplied,
	model.StateScreening,
	model.StateInterviewing,
	model.StateOffer,
	model.StateAccepted,
}

// Funnel counts how many applications reached each stage (section 16).
// An application that reached interviewing is also counted in applied and
// screening, whatever its current state. Stages are derived from the
// history and the current state, so a saved → applied → rejected app counts
// as saved and applied.
type Funnel struct {
	Total        int
	Saved        int
	Applied      int
	Screening    int
	Interviewing int
	Offer        int
	Accepted     int

	// Current terminal outcomes.
	Rejected  int
	Withdrawn int
	Declined  int
	Dismissed int

	// ResponseRate is Screening / Applied: the share of applications that
	// got a human response moving them forward. A rejection right after
	// applying is not counted, since it is usually automated. 0 when
	// nothing was applied.
	ResponseRate float64

	// Conversion is the rate between consecutive stages, from saved →
	// applied to offer → accepted.
	Conversion []StageConversion
}

// StageConversion is the share of applications at From that reached To.
type StageConversion struct {
	From string
	To   string
	Rate float64 // 0 when nothing reached From
}

// reachedRank returns the furthest index in progression the application
// reached, or -1 if none.
func reachedRank(a model.Application) int {
	best := slices.Index(progression, a.State)
	for _, t := range a.History {
		if r := slices.Index(progression, t.To); r > best {
			best = r
		}
	}
	return best
}

// ComputeFunnel builds the [Funnel] of apps. (Go does not allow a function
// and a type with the same name, hence not "Funnel".)
func ComputeFunnel(apps []model.Application) Funnel {
	var f Funnel
	reached := make([]int, len(progression))
	for _, a := range apps {
		f.Total++
		r := reachedRank(a)
		for i := 0; i <= r; i++ {
			reached[i]++
		}
		switch a.State {
		case model.StateRejected:
			f.Rejected++
		case model.StateWithdrawn:
			f.Withdrawn++
		case model.StateDeclined:
			f.Declined++
		case model.StateDismissed:
			f.Dismissed++
		}
	}
	f.Saved, f.Applied, f.Screening = reached[1], reached[2], reached[3]
	f.Interviewing, f.Offer, f.Accepted = reached[4], reached[5], reached[6]
	f.ResponseRate = ratio(f.Screening, f.Applied)
	for i := 1; i+1 < len(progression); i++ {
		f.Conversion = append(f.Conversion, StageConversion{
			From: progression[i],
			To:   progression[i+1],
			Rate: ratio(reached[i+1], reached[i]),
		})
	}
	return f
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// MedianTimeToApply is the median time between a job first appearing
// (jobsFirstSeen, by job id) and its first transition to applied. Apps
// never applied or with no first-seen time are skipped; negative gaps
// (applied before the job was collected) count as zero. With an even count
// the median is the mean of the two middle values. Returns 0 with no data.
func MedianTimeToApply(apps []model.Application, jobsFirstSeen map[string]time.Time) time.Duration {
	var gaps []time.Duration
	for _, a := range apps {
		seen, ok := jobsFirstSeen[a.JobID]
		if !ok || seen.IsZero() {
			continue
		}
		for _, t := range a.History {
			if t.To != model.StateApplied {
				continue
			}
			gaps = append(gaps, max(t.At.Sub(seen), 0))
			break
		}
	}
	if len(gaps) == 0 {
		return 0
	}
	slices.Sort(gaps)
	n := len(gaps)
	if n%2 == 1 {
		return gaps[n/2]
	}
	return (gaps[n/2-1] + gaps[n/2]) / 2
}
