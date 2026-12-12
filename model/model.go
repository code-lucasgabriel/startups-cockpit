// Package model holds the types shared by every part of the cockpit:
// collectors produce RawJob, the normalizer turns it into Job, the scorer
// produces Score, and the pipeline tracks Application.
package model

import "time"

// Eligibility says whether a job can be done from Brazil.
type Eligibility string

const (
	EligibleYes     Eligibility = "yes"
	EligibleNo      Eligibility = "no"
	EligibleUnknown Eligibility = "unknown"
)

// Seniority levels, ordered. Empty string means not detected.
type Seniority string

const (
	SeniorityIntern Seniority = "intern"
	SeniorityJunior Seniority = "junior"
	SeniorityMid    Seniority = "mid"
	SenioritySenior Seniority = "senior"
	SeniorityStaff  Seniority = "staff"
)

// SeniorityOrder lists the levels from lowest to highest.
var SeniorityOrder = []Seniority{SeniorityIntern, SeniorityJunior, SeniorityMid, SenioritySenior, SeniorityStaff}

// Rank returns the position of s in SeniorityOrder, or -1 if unknown.
func (s Seniority) Rank() int {
	for i, v := range SeniorityOrder {
		if v == s {
			return i
		}
	}
	return -1
}

// Contract types. Empty string means not detected.
const (
	ContractContractor = "contractor"
	ContractEOR        = "eor"
	ContractPJ         = "pj"
	ContractCLT        = "clt"
)

// Job families. Empty string means not detected.
const (
	FamilyPlatform = "platform"
	FamilyInfra    = "infra"
	FamilyDevtools = "devtools"
	FamilyData     = "data"
	FamilyFrontend = "frontend"
	FamilyBackend  = "backend"
	FamilyWeb3     = "web3"
	FamilyMobile   = "mobile"
)

// RawJob is what a collector returns, before any normalization.
type RawJob struct {
	Source      string `json:"source"`       // e.g. "greenhouse", "hn"
	ExternalID  string `json:"external_id"`  // id inside the source
	Company     string `json:"company"`      // display name
	CompanySlug string `json:"company_slug"` // ATS slug or derived id
	Title       string `json:"title"`
	URL         string `json:"url"`
	Location    string `json:"location"`
	Remote      bool   `json:"remote"`
	Description string `json:"description"` // plain text, HTML stripped
	SalaryText  string `json:"salary_text,omitempty"`
	// Structured compensation when the source provides it (e.g. Ashby).
	SalaryMin    float64           `json:"salary_min,omitempty"`
	SalaryMax    float64           `json:"salary_max,omitempty"`
	SalaryCurr   string            `json:"salary_currency,omitempty"`
	SalaryPeriod string            `json:"salary_period,omitempty"` // year | month | hour
	Tags         []string          `json:"tags,omitempty"`
	PostedAt     time.Time         `json:"posted_at,omitzero"`
	Extra        map[string]string `json:"extra,omitempty"`
}

// Company is an entry of the company registry (company -> ATS + slug).
type Company struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Domain  string   `json:"domain,omitempty"`
	ATS     string   `json:"ats,omitempty"` // greenhouse | lever | ashby
	ATSSlug string   `json:"ats_slug,omitempty"`
	Tags    []string `json:"tags,omitempty"` // e.g. "yc", "seed", "series-a", "web3", "open-source", "hq:BR"
	Source  string   `json:"source,omitempty"`
}

// Job is a normalized job.
type Job struct {
	ID                  string      `json:"id"` // "{source}:{company}:{external_id}"
	CompanyID           string      `json:"company_id"`
	Company             string      `json:"company"`
	Title               string      `json:"title"`
	URL                 string      `json:"url"`
	Location            string      `json:"location,omitempty"`
	Family              string      `json:"family,omitempty"`
	Seniority           Seniority   `json:"seniority,omitempty"`
	BrazilEligible      Eligibility `json:"brazil_eligible"`
	EligibilityEvidence string      `json:"eligibility_evidence,omitempty"`
	ContractType        string      `json:"contract_type,omitempty"`
	Currency            string      `json:"currency,omitempty"`
	SalaryMinUSDYear    int         `json:"salary_min_usd_year,omitempty"`
	SalaryMaxUSDYear    int         `json:"salary_max_usd_year,omitempty"`
	SkillsRequired      []string    `json:"skills_required,omitempty"`
	SkillsNice          []string    `json:"skills_nice,omitempty"`
	Tags                []string    `json:"tags,omitempty"` // company + job tags used by goals
	InterviewHints      []string    `json:"interview_hints,omitempty"`
	Description         string      `json:"description,omitempty"`
	FirstSeen           time.Time   `json:"first_seen"`
	LastSeen            time.Time   `json:"last_seen"`
	Source              string      `json:"source"`
}

// Score is the result of scoring a job against a profile.
type Score struct {
	JobID           string    `json:"job_id"`
	Fit             int       `json:"fit"`       // 0-100
	Readiness       int       `json:"readiness"` // 0-100
	BiggestGap      string    `json:"biggest_gap,omitempty"`
	Decision        string    `json:"decision,omitempty"`
	Breakdown       Breakdown `json:"breakdown"`
	HardFilterFails []string  `json:"hard_filter_fails,omitempty"`
	VerifyLocation  bool      `json:"verify_location,omitempty"` // brazil_eligible == unknown
}

// Passed reports whether the job survived every hard filter.
func (s Score) Passed() bool { return len(s.HardFilterFails) == 0 }

// Breakdown explains where each point of the fit came from.
type Breakdown struct {
	Components    []Component `json:"components"`
	SkillsMatched []string    `json:"skills_matched,omitempty"` // level >= 2
	SkillsWeak    []string    `json:"skills_weak,omitempty"`    // level 1
	SkillsMissing []string    `json:"skills_missing,omitempty"` // level 0
	GoalsMet      []string    `json:"goals_met,omitempty"`
	GoalsUnmet    []string    `json:"goals_unmet,omitempty"`
	Summary       string      `json:"summary,omitempty"`
}

// Component is one weighted subscore.
type Component struct {
	Name     string  `json:"name"`
	Value    float64 `json:"value"`    // 0-1
	Weight   float64 `json:"weight"`   // 0-1
	Weighted float64 `json:"weighted"` // value * weight
	Detail   string  `json:"detail,omitempty"`
}

// Application states.
const (
	StateNew          = "new"
	StateSaved        = "saved"
	StateDismissed    = "dismissed"
	StateApplied      = "applied"
	StateScreening    = "screening"
	StateInterviewing = "interviewing"
	StateOffer        = "offer"
	StateAccepted     = "accepted"
	StateRejected     = "rejected"
	StateDeclined     = "declined"
	StateWithdrawn    = "withdrawn"
)

// Application is a job's place in the personal pipeline.
type Application struct {
	JobID   string       `json:"job_id"`
	State   string       `json:"state"`
	History []Transition `json:"history"`
	Notes   string       `json:"notes,omitempty"`
	// What was asked in each interview round, by track id (e.g. "system_design").
	InterviewLog []string  `json:"interview_log,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitzero"`
}

// Transition records a state change.
type Transition struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
	Note string    `json:"note,omitempty"`
}

// Evidence is a recorded practice result for a track item.
type Evidence struct {
	ID         int64     `json:"id,omitempty"`
	TrackID    string    `json:"track_id"`
	ItemID     string    `json:"item_id"`
	At         time.Time `json:"at"`
	Minutes    int       `json:"minutes,omitempty"`
	SelfScore  int       `json:"self_score,omitempty"` // 1-5 rubric
	Link       string    `json:"link,omitempty"`
	Note       string    `json:"note,omitempty"`
	NextReview time.Time `json:"next_review,omitzero"`
	// Source is the practice platform an imported solve came from; "" for
	// evidence the user recorded.
	Source string `json:"source,omitempty"`
}

// Practice platforms whose solves are imported.
const (
	PlatformLeetCode   = "leetcode"
	PlatformCodeforces = "codeforces"
	PlatformCSES       = "cses"
)

// PracticeAccount is a connected practice platform. Handle is the public
// user name; Secret is the session cookie, needed where the solved list is
// private. The rest is what the last sync found.
type PracticeAccount struct {
	Platform string
	Handle   string
	Secret   string

	SyncedAt  time.Time // last sync that succeeded; zero when never
	SyncError string    // last sync's error; "" when it succeeded
	Solved    int       // distinct problems accepted
	Points    float64   // solved weighted by difficulty
	Rating    int       // highest contest rating, 0 when none
}

// Connected reports whether the account has what its platform needs: CSES
// only shows solves to a logged-in user, LeetCode works with either.
func (a PracticeAccount) Connected() bool {
	switch a.Platform {
	case PlatformCSES:
		return a.Secret != ""
	case PlatformLeetCode:
		return a.Handle != "" || a.Secret != ""
	}
	return a.Handle != ""
}

// Track ids used by readiness weights. Other tracks (positioning, star,
// negotiation) exist but do not weigh in the interview loop.
const (
	TrackLiveCoding   = "live_coding"
	TrackSystemDesign = "system_design"
	TrackCodeReview   = "code_review"
	TrackScreenings   = "screenings"
	TrackEnglish      = "english"
	TrackPositioning  = "positioning"
	TrackSTAR         = "star"
	TrackNegotiation  = "negotiation"
)

// LoopTracks are the tracks that make up an interview loop, in display order.
var LoopTracks = []string{TrackLiveCoding, TrackSystemDesign, TrackCodeReview, TrackScreenings, TrackEnglish}

// Startup states in the direct-outreach list.
const (
	LeadNew       = "new"       // found, not contacted yet
	LeadContacted = "contacted" // email sent
	LeadReplied   = "replied"   // they answered
	LeadDiscarded = "discarded" // not interesting
)

// LeadStates lists the outreach states in display order.
var LeadStates = []string{LeadNew, LeadContacted, LeadReplied, LeadDiscarded}

// Startup is a company that raised a recent round, found in the news, with
// the contacts its own site publishes. It is a lead for direct outreach:
// startups that just raised are the likeliest to be hiring.
type Startup struct {
	ID          string    `json:"id"` // folded name, e.g. "vereda"
	Name        string    `json:"name"`
	Domain      string    `json:"domain,omitempty"`
	DomainSure  bool      `json:"domain_sure,omitempty"` // set by the user, or a .br / Portuguese site that names the company
	Brazil      bool      `json:"brazil,omitempty"`      // amount in R$, a tracked Brazilian fund, or a .br / Portuguese site
	Stage       string    `json:"stage,omitempty"`       // pre-seed | seed | series-a | ""
	Amount      string    `json:"amount,omitempty"`      // as written, e.g. "R$ 30 milhões"
	Investors   []string  `json:"investors,omitempty"`   // tracked funds named in the news
	Headline    string    `json:"headline"`
	NewsURL     string    `json:"news_url"`
	Outlet      string    `json:"outlet,omitempty"`
	RoundAt     time.Time `json:"round_at"`
	Emails      []Contact `json:"emails,omitempty"`
	CareersURL  string    `json:"careers_url,omitempty"`
	LinkedIn    string    `json:"linkedin,omitempty"` // company page, when the site links it
	ATS         string    `json:"ats,omitempty"`
	ATSSlug     string    `json:"ats_slug,omitempty"`
	CheckedAt   time.Time `json:"checked_at,omitzero"`
	CheckError  string    `json:"check_error,omitempty"`
	Status      string    `json:"status"`
	Notes       string    `json:"notes,omitempty"`
	ContactedAt time.Time `json:"contacted_at,omitzero"`
	FirstSeen   time.Time `json:"first_seen"`
}

// Contact kinds, best first for a job-seeker.
const (
	ContactHiring  = "hiring"  // jobs@, vagas@, carreiras@, rh@, talentos@, people@
	ContactPerson  = "person"  // looks like a person (ana@, joao.silva@)
	ContactGeneral = "general" // contato@, hello@, oi@
)

// Contact is an email address the company publishes on its own site.
type Contact struct {
	Email string `json:"email"`
	Kind  string `json:"kind"`
	Page  string `json:"page"` // where it was found
}
