package model

import (
	"slices"
	"time"
)

// Reasons a job can be dismissed with. They are what the cockpit learns
// from: see pipeline.Suggest.
const (
	ReasonArea      = "area"       // not my area (family)
	ReasonTooSenior = "too_senior" // the level asked is above mine
	ReasonTooJunior = "too_junior" // the level asked is below mine
	ReasonCompany   = "company"    // the company does not interest me
	ReasonStack     = "stack"      // a stack I do not want to work with
	ReasonSalary    = "salary"     // pay too low
	ReasonLocation  = "location"   // location or timezone
	ReasonOther     = "other"
)

// DismissReasons lists every reason, in the order they are offered.
var DismissReasons = []string{
	ReasonArea, ReasonTooSenior, ReasonTooJunior, ReasonCompany,
	ReasonStack, ReasonSalary, ReasonLocation, ReasonOther,
}

// IsDismissReason reports whether r is one of DismissReasons.
func IsDismissReason(r string) bool {
	return slices.Contains(DismissReasons, r)
}

// Dismissal records why a job was dismissed, with a snapshot of the job
// attributes the learning rules look at, taken when it was dismissed.
type Dismissal struct {
	JobID     string    `json:"job_id"`
	Reason    string    `json:"reason"`
	CompanyID string    `json:"company_id,omitempty"`
	Company   string    `json:"company,omitempty"`
	Family    string    `json:"family,omitempty"`
	Seniority Seniority `json:"seniority,omitempty"`
	// Skills are the job's required skills, or its nice-to-have ones when it
	// lists no required skill, in the order the posting gives them.
	Skills []string  `json:"skills,omitempty"`
	At     time.Time `json:"at"`
}

// MutedCompany is a company whose jobs are hidden from the feed until the
// user undoes the mute.
type MutedCompany struct {
	Key   string    `json:"key"`    // store.CompanyKey of its jobs
	Name  string    `json:"name"`   // as shown to the user
	JobID string    `json:"job_id"` // the dismissal that muted it
	At    time.Time `json:"at"`
}
