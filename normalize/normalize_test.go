package normalize

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/normalize")

var testNow = time.Date(2026, 12, 2, 9, 0, 0, 0, time.FixedZone("BRT", -3*3600))

type fixture struct {
	Raw     model.RawJob   `json:"raw"`
	Company *model.Company `json:"company"`
}

// TestGolden normalizes every testdata/normalize/*.json fixture and compares
// the full Job with the matching .golden file. Run with -update to rewrite
// the golden files after an intended rule change, then review the diff.
func TestGolden(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "testdata", "normalize", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures found")
	}
	n := New(nil, profile.DefaultConfig())
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var fx fixture
			if err := json.Unmarshal(b, &fx); err != nil {
				t.Fatal(err)
			}
			job := n.Normalize(fx.Raw, fx.Company, testNow)
			got, err := json.MarshalIndent(job, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			golden := strings.TrimSuffix(f, ".json") + ".golden"
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run go test ./normalize -update to create it)", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("Normalize output differs from %s:\n--- got\n%s\n--- want\n%s", golden, got, want)
			}
		})
	}
}

func TestNormalizeFields(t *testing.T) {
	n := New(nil, profile.DefaultConfig())
	raw := model.RawJob{
		Source:      "greenhouse",
		ExternalID:  "42",
		Company:     "Acme",
		CompanySlug: "acme",
		Title:       "Senior Platform Engineer",
		URL:         "https://example.com/42",
		Location:    "Remote - LATAM",
		Remote:      true,
		Description: "Go and Kubernetes. Salary: R$ 20.000 /mês. Contratação PJ.",
	}
	job := n.Normalize(raw, nil, testNow)
	if job.ID != "greenhouse:acme:42" || job.CompanyID != "acme" || job.Company != "Acme" {
		t.Errorf("ids: %q %q %q", job.ID, job.CompanyID, job.Company)
	}
	if job.Family != model.FamilyPlatform || job.Seniority != model.SenioritySenior {
		t.Errorf("family/seniority: %q %q", job.Family, job.Seniority)
	}
	if job.BrazilEligible != model.EligibleYes || job.EligibilityEvidence != "Location: Remote - LATAM" {
		t.Errorf("eligibility: %q %q", job.BrazilEligible, job.EligibilityEvidence)
	}
	if job.ContractType != model.ContractPJ || job.Currency != "BRL" {
		t.Errorf("contract/currency: %q %q", job.ContractType, job.Currency)
	}
	if job.SalaryMinUSDYear != 48000 || job.SalaryMaxUSDYear != 48000 {
		t.Errorf("salary: %d-%d, want 48000", job.SalaryMinUSDYear, job.SalaryMaxUSDYear)
	}
	if !job.FirstSeen.Equal(testNow) || !job.LastSeen.Equal(testNow) {
		t.Errorf("seen: %v %v", job.FirstSeen, job.LastSeen)
	}
	if job.Description != raw.Description || job.Source != "greenhouse" || job.URL != raw.URL {
		t.Error("description/source/url not kept")
	}
}

func TestNormalizeCompanyFallbacks(t *testing.T) {
	n := New(nil, profile.DefaultConfig())
	// Slug from the company registry, name from the registry.
	job := n.Normalize(model.RawJob{Source: "lever", ExternalID: "x"}, &model.Company{ID: "reg-id", Name: "Registry Name"}, testNow)
	if job.ID != "lever:reg-id:x" || job.Company != "Registry Name" {
		t.Errorf("registry fallback: %q %q", job.ID, job.Company)
	}
	// Slug derived from the display name.
	job = n.Normalize(model.RawJob{Source: "hn", ExternalID: "1", Company: "Pagamentos Ágeis S.A."}, nil, testNow)
	if job.CompanyID != "pagamentos-ageis-s-a" {
		t.Errorf("slug = %q", job.CompanyID)
	}
}

func TestNormalizeSalarySources(t *testing.T) {
	n := New(nil, profile.DefaultConfig())
	cases := []struct {
		name     string
		raw      model.RawJob
		min, max int
		currency string
	}{
		{
			name: "structured wins over text",
			raw:  model.RawJob{SalaryMin: 5000, SalaryMax: 6000, SalaryCurr: "usd", SalaryPeriod: "monthly", SalaryText: "$1"},
			min:  60000, max: 72000, currency: "USD",
		},
		{
			name: "structured min only, period inferred",
			raw:  model.RawJob{SalaryMin: 90000, SalaryCurr: "USD"},
			min:  90000, max: 90000, currency: "USD",
		},
		{
			name: "structured max only, currency from text",
			raw:  model.RawJob{SalaryMax: 15000, SalaryPeriod: "month", Description: "Pagamento em R$"},
			min:  36000, max: 36000, currency: "BRL",
		},
		{
			name: "structured with no currency anywhere defaults to USD",
			raw:  model.RawJob{SalaryMin: 100000, SalaryMax: 120000, SalaryPeriod: "annual"},
			min:  100000, max: 120000, currency: "USD",
		},
		{
			name: "structured hourly",
			raw:  model.RawJob{SalaryMin: 50, SalaryMax: 50, SalaryCurr: "USD", SalaryPeriod: "HOURLY"},
			min:  104000, max: 104000, currency: "USD",
		},
		{
			name: "salary text before description",
			raw:  model.RawJob{SalaryText: "€60k-€80k", Description: "$1,000,000/year"},
			min:  65217, max: 86957, currency: "EUR",
		},
		{
			name: "description fallback",
			raw:  model.RawJob{Description: "Pay: $8,000 - $10,000/month"},
			min:  96000, max: 120000, currency: "USD",
		},
		{
			name: "unknown currency keeps currency but no USD value",
			raw:  model.RawJob{SalaryText: "£70,000 per year"},
			min:  0, max: 0, currency: "GBP",
		},
		{
			name: "no salary",
			raw:  model.RawJob{Description: "Competitive pay in USD"},
			min:  0, max: 0, currency: "USD",
		},
		// Real cases from boards that label every amount USD per year.
		{
			name: "structured INR range sent as USD is dropped",
			raw:  model.RawJob{SalaryMin: 3_000_000, SalaryMax: 5_000_000, SalaryCurr: "USD", SalaryPeriod: "year"},
			min:  0, max: 0, currency: "USD",
		},
		{
			name: "structured hourly rate labelled yearly",
			raw:  model.RawJob{SalaryMin: 40, SalaryMax: 150, SalaryCurr: "USD", SalaryPeriod: "year"},
			min:  83200, max: 312000, currency: "USD",
		},
		{
			name: "structured monthly BRL labelled yearly",
			raw:  model.RawJob{SalaryMin: 4500, SalaryMax: 4500, SalaryCurr: "BRL", SalaryPeriod: "year"},
			min:  10800, max: 10800, currency: "BRL",
		},
		{
			name: "description benefits before the pay range",
			raw: model.RawJob{Description: "- Professional Development Reimbursement of $2,500 each year\n" +
				"- $500 stipend for remote office setup in first year + $400 each following year\n" +
				"- Internet reimbursement up to $75 per month\nCompensation\n$135,000 - $195,000"},
			min: 135000, max: 195000, currency: "USD",
		},
		{
			name: "description meal voucher is not pay",
			raw:  model.RawJob{Description: "Benefícios:\n- Vale refeição - R$ 32,94 ;VT e VR no cartão Caju;"},
			min:  0, max: 0, currency: "BRL",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			job := n.Normalize(c.raw, nil, testNow)
			if job.SalaryMinUSDYear != c.min || job.SalaryMaxUSDYear != c.max || job.Currency != c.currency {
				t.Errorf("got %d-%d %s, want %d-%d %s", job.SalaryMinUSDYear, job.SalaryMaxUSDYear, job.Currency, c.min, c.max, c.currency)
			}
		})
	}
}

func TestNormalizePeriod(t *testing.T) {
	cases := map[string]string{"YEAR": PeriodYear, "annual": PeriodYear, "Monthly": PeriodMonth, "hr": PeriodHour, "week": "", "": ""}
	for in, want := range cases {
		if got := normalizePeriod(in); got != want {
			t.Errorf("normalizePeriod(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizerConcurrent(t *testing.T) {
	n := New(nil, profile.DefaultConfig())
	raw := model.RawJob{Source: "s", ExternalID: "1", Title: "Senior Go Engineer", Description: "Go, Kafka. Nice to have: Rust"}
	done := make(chan model.Job)
	for range 8 {
		go func() { done <- n.Normalize(raw, nil, testNow) }()
	}
	for range 8 {
		j := <-done
		if len(j.SkillsRequired) != 2 || len(j.SkillsNice) != 1 {
			t.Errorf("skills: %v %v", j.SkillsRequired, j.SkillsNice)
		}
	}
}
