package normalize

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// auditJob is one real job posting with the values a person read from it.
// The description is a trimmed excerpt that keeps the evidence (pay lines,
// location lines and eligibility sentences) and the noise that used to fool
// the rules (benefit amounts, deal sizes, market mentions).
type auditJob struct {
	Source      string  `json:"source"`
	Title       string  `json:"title"`
	Company     string  `json:"company"`
	Location    string  `json:"location"`
	Remote      bool    `json:"remote"`
	Description string  `json:"description"`
	SalaryText  string  `json:"salary_text,omitempty"`
	SalaryMin   float64 `json:"salary_min,omitempty"`
	SalaryMax   float64 `json:"salary_max,omitempty"`
	SalaryCurr  string  `json:"salary_currency,omitempty"`
	SalaryPer   string  `json:"salary_period,omitempty"`
	Note        string  `json:"note,omitempty"`
	Want        struct {
		Engineering bool              `json:"engineering"`
		Family      string            `json:"family"`
		Seniority   model.Seniority   `json:"seniority"`
		Eligible    model.Eligibility `json:"eligible"`
		SalaryMin   int               `json:"salary_min_usd_year"`
		SalaryMax   int               `json:"salary_max_usd_year"`
	} `json:"want"`
}

// Minimum accuracy per field on the labeled set. Eligibility also allows no
// false "yes" at all: it sends the person to a job they cannot take.
const auditMinAccuracy = 0.90

// TestAudit runs the normalizer on real job postings labeled by hand and
// reports the accuracy of each field. Run with -v for the table and every
// miss. COCKPIT_AUDIT_FILE points it at another labeled file.
func TestAudit(t *testing.T) {
	path := os.Getenv("COCKPIT_AUDIT_FILE")
	if path == "" {
		path = "testdata/audit_jobs.json"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var jobs []auditJob
	if err := json.Unmarshal(b, &jobs); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("COCKPIT_AUDIT_FILE") == "" && len(jobs) < 50 {
		t.Fatalf("only %d labeled jobs, want >= 50", len(jobs))
	}

	type tally struct{ ok, n int }
	fields := []string{"engineering", "family", "seniority", "eligibility", "salary"}
	score := map[string]*tally{}
	for _, f := range fields {
		score[f] = &tally{}
	}
	var misses []string
	falseYes := 0
	check := func(field string, j auditJob, ok bool, got, want any) {
		s := score[field]
		s.n++
		if ok {
			s.ok++
			return
		}
		misses = append(misses, fmt.Sprintf("%-11s %q @ %s: got %v, want %v", field, j.Title, j.Company, got, want))
	}

	n := New(nil, profile.DefaultConfig())
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, j := range jobs {
		raw := model.RawJob{
			Source: j.Source, Title: j.Title, Company: j.Company, Location: j.Location,
			Remote: j.Remote, Description: j.Description, SalaryText: j.SalaryText,
			SalaryMin: j.SalaryMin, SalaryMax: j.SalaryMax, SalaryCurr: j.SalaryCurr, SalaryPeriod: j.SalaryPer,
		}
		got := n.Normalize(raw, nil, now)
		w := j.Want

		eng := IsEngineeringRole(j.Title)
		check("engineering", j, eng == w.Engineering, eng, w.Engineering)
		// Family and level only matter for the jobs that reach the feed.
		if w.Engineering {
			check("family", j, got.Family == w.Family, fmt.Sprintf("%q", got.Family), fmt.Sprintf("%q", w.Family))
			check("seniority", j, got.Seniority == w.Seniority, fmt.Sprintf("%q", got.Seniority), fmt.Sprintf("%q", w.Seniority))
		}
		check("eligibility", j, got.BrazilEligible == w.Eligible, fmt.Sprintf("%s (%s)", got.BrazilEligible, got.EligibilityEvidence), w.Eligible)
		if got.BrazilEligible == model.EligibleYes && w.Eligible != model.EligibleYes {
			falseYes++
		}
		salOK := closeTo(got.SalaryMinUSDYear, w.SalaryMin) && closeTo(got.SalaryMaxUSDYear, w.SalaryMax)
		check("salary", j, salOK,
			fmt.Sprintf("%d-%d %s", got.SalaryMinUSDYear, got.SalaryMaxUSDYear, got.Currency),
			fmt.Sprintf("%d-%d", w.SalaryMin, w.SalaryMax))
	}

	var tbl strings.Builder
	fmt.Fprintf(&tbl, "audit of %d real jobs (%s)\n", len(jobs), path)
	fmt.Fprintf(&tbl, "%-12s %8s %8s\n", "field", "correct", "accuracy")
	for _, f := range fields {
		s := score[f]
		fmt.Fprintf(&tbl, "%-12s %4d/%-3d %7.1f%%\n", f, s.ok, s.n, 100*accuracy(s.ok, s.n))
	}
	fmt.Fprintf(&tbl, "%-12s %8d\n", "false yes", falseYes)
	t.Log("\n" + tbl.String())
	if len(misses) > 0 {
		t.Log("misses:\n  " + strings.Join(misses, "\n  "))
	}

	for _, f := range fields {
		if s := score[f]; accuracy(s.ok, s.n) < auditMinAccuracy {
			t.Errorf("%s accuracy %.1f%% (%d/%d), want >= %.0f%%", f, 100*accuracy(s.ok, s.n), s.ok, s.n, 100*auditMinAccuracy)
		}
	}
	if falseYes > 0 {
		t.Errorf("%d jobs marked eligible from Brazil that are not, want 0", falseYes)
	}
}

func accuracy(ok, n int) float64 {
	if n == 0 {
		return 1
	}
	return float64(ok) / float64(n)
}

// closeTo accepts 5% off: labels are read from the text, while the
// normalizer may use the source's structured value, rounded differently.
func closeTo(got, want int) bool {
	if want == 0 || got == 0 {
		return got == want
	}
	return math.Abs(float64(got-want)) <= 0.05*float64(want)
}
