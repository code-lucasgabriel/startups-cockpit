package pipeline

import (
	"fmt"
	"sort"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// DefaultFollowUpAfter is how long an active application waits without any
// change before a follow-up is suggested (section 4.7).
const DefaultFollowUpAfter = 7 * 24 * time.Hour

// followUpStates are the states where the next move is the company's.
var followUpStates = map[string]string{
	model.StateApplied:      "aplicada",
	model.StateScreening:    "em triagem",
	model.StateInterviewing: "em entrevistas",
	model.StateOffer:        "com oferta",
}

// FollowUp is a reminder for an application that has been quiet too long.
type FollowUp struct {
	JobID       string
	State       string
	Since       time.Time // time of the last transition
	DaysWaiting int       // whole days since Since
	Message     string    // Portuguese, ready to show
}

// FollowUps lists applications in applied, screening, interviewing or offer
// whose last transition is older than after (DefaultFollowUpAfter when
// after <= 0), oldest first. Applications with no history are skipped.
func FollowUps(apps []model.Application, now time.Time, after time.Duration) []FollowUp {
	if after <= 0 {
		after = DefaultFollowUpAfter
	}
	var out []FollowUp
	for _, a := range apps {
		label, ok := followUpStates[a.State]
		if !ok {
			continue
		}
		since, ok := lastChange(a)
		if !ok {
			continue
		}
		waited := now.Sub(since)
		if waited <= after {
			continue
		}
		days := int(waited / (24 * time.Hour))
		out = append(out, FollowUp{
			JobID:       a.JobID,
			State:       a.State,
			Since:       since,
			DaysWaiting: days,
			Message:     fmt.Sprintf("Vaga %s há %d dias sem resposta. Vale mandar um follow-up.", label, days),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].JobID < out[j].JobID
	})
	return out
}
