package score

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func loadExampleProfile(t *testing.T) *profile.Profile {
	t.Helper()
	p, err := profile.LoadProfile("../config/profile.example.yaml")
	if err != nil {
		t.Fatalf("load profile: %v", err)
	}
	return p
}

// exampleJob is the normalized job of section 7.3, with an early-stage tag.
func exampleJob() model.Job {
	return model.Job{
		ID:               "ashby:acme:3f2c",
		CompanyID:        "acme",
		Title:            "Platform Engineer",
		URL:              "https://jobs.ashbyhq.com/acme/3f2c",
		Family:           "platform",
		Seniority:        model.SeniorityMid,
		BrazilEligible:   model.EligibleYes,
		ContractType:     model.ContractContractor,
		Currency:         "USD",
		SalaryMinUSDYear: 70000,
		SalaryMaxUSDYear: 100000,
		SkillsRequired:   []string{"go", "kubernetes", "postgresql", "terraform"},
		SkillsNice:       []string{"kafka", "rust"},
		Tags:             []string{"early-stage"},
		Source:           "ashby",
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func comp(t *testing.T, s model.Score, name string) model.Component {
	t.Helper()
	for _, c := range s.Breakdown.Components {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("component %q not found", name)
	return model.Component{}
}

// TestSection84Example reproduces the worked example of section 8.4.
func TestSection84Example(t *testing.T) {
	s := Fit(exampleJob(), loadExampleProfile(t), profile.DefaultConfig())

	if s.Fit != 74 {
		t.Errorf("fit = %d, want 74", s.Fit)
	}
	for _, c := range s.Breakdown.Components {
		if c.Name == ComponentGoals && c.Detail != "2.60/3.60" {
			t.Errorf("goals detail = %q, want 2.60/3.60", c.Detail)
		}
	}
	if !s.Passed() || s.VerifyLocation {
		t.Errorf("passed=%v verify=%v fails=%v", s.Passed(), s.VerifyLocation, s.HardFilterFails)
	}
	want := []struct {
		name            string
		value, weighted float64
	}{
		{ComponentSkills, 0.5667, 0.2267},
		{ComponentFamily, 1.0, 0.200},
		{ComponentGoals, 0.7222, 0.1444},
		{ComponentSeniority, 0.70, 0.070},
		{ComponentCompensation, 1.00, 0.100},
	}
	if len(s.Breakdown.Components) != len(want) {
		t.Fatalf("components = %d", len(s.Breakdown.Components))
	}
	for i, w := range want {
		c := s.Breakdown.Components[i]
		if c.Name != w.name || !near(c.Value, w.value) || !near(c.Weighted, w.weighted) {
			t.Errorf("component %d = %+v, want %+v", i, c, w)
		}
	}
	b := s.Breakdown
	if !slices.Equal(b.SkillsMatched, []string{"go", "kubernetes", "postgresql"}) {
		t.Errorf("matched = %v", b.SkillsMatched)
	}
	if !slices.Equal(b.SkillsWeak, []string{"terraform", "kafka"}) {
		t.Errorf("weak = %v", b.SkillsWeak)
	}
	if !slices.Equal(b.SkillsMissing, []string{"rust"}) {
		t.Errorf("missing = %v", b.SkillsMissing)
	}
	if !slices.Equal(b.GoalsMet, []string{"international_company", "usd_pay", "early_stage"}) {
		t.Errorf("goals met = %v", b.GoalsMet)
	}
	if !slices.Equal(b.GoalsUnmet, []string{"web3_infra", "open_source"}) {
		t.Errorf("goals unmet = %v", b.GoalsUnmet)
	}
	for _, frag := range []string{
		"Batem: go (3), kubernetes (2), postgresql (2).",
		"Fracas: terraform (1)",
		"Faltam: rust.",
		"web3 infra",
	} {
		if !strings.Contains(b.Summary, frag) {
			t.Errorf("summary %q lacks %q", b.Summary, frag)
		}
	}
	wantSummary := "Batem: go (3), kubernetes (2), postgresql (2). Fracas: terraform (1), kafka (1). Faltam: rust. Metas não atendidas: web3 infra, open source."
	if b.Summary != wantSummary {
		t.Errorf("summary = %q\nwant      %q", b.Summary, wantSummary)
	}
}

func TestHardFilters(t *testing.T) {
	saoPaulo := func(p *profile.Profile) {
		p.Location.Timezone = "America/Sao_Paulo"
		p.Location.MaxTZDiffHours = 5
	}
	tests := []struct {
		name       string
		job        func(*model.Job)
		prof       func(*profile.Profile)
		wantPrefix []string
		wantVerify bool
	}{
		{name: "all pass"},
		{name: "not eligible", job: func(j *model.Job) { j.BrazilEligible = model.EligibleNo }, wantPrefix: []string{"eligibility: vaga não elegível do Brasil"}},
		{name: "eligibility unknown passes with verify", job: func(j *model.Job) { j.BrazilEligible = model.EligibleUnknown }, wantVerify: true},
		{name: "eligibility empty passes with verify", job: func(j *model.Job) { j.BrazilEligible = "" }, wantVerify: true},
		{name: "salary below floor", job: func(j *model.Job) { j.SalaryMaxUSDYear = 30000 }, wantPrefix: []string{"salary: "}},
		{name: "salary equal floor passes", job: func(j *model.Job) { j.SalaryMaxUSDYear = 36000 }},
		{name: "salary not informed passes", job: func(j *model.Job) { j.SalaryMaxUSDYear = 0 }},
		{name: "salary with no floor passes", job: func(j *model.Job) { j.SalaryMaxUSDYear = 1000 }, prof: func(p *profile.Profile) { p.Compensation.Floor = nil }},
		{name: "salary uses BRL floor via FX", job: func(j *model.Job) { j.SalaryMaxUSDYear = 20000 }, prof: func(p *profile.Profile) {
			p.Compensation.Floor = map[string]float64{"BRL_month": 9000} // 9000*12/5 = 21600
		}, wantPrefix: []string{"salary: "}},
		{name: "seniority outside accept", job: func(j *model.Job) { j.Seniority = model.SenioritySenior }, wantPrefix: []string{"seniority: senior fora da faixa aceita (junior, mid)"}},
		{name: "seniority not set passes", job: func(j *model.Job) { j.Seniority = "" }},
		{name: "seniority accept empty passes", job: func(j *model.Job) { j.Seniority = model.SeniorityStaff }, prof: func(p *profile.Profile) { p.Seniority.Accept = nil }},
		{name: "contract not accepted", job: func(j *model.Job) { j.ContractType = model.ContractCLT }, prof: func(p *profile.Profile) { p.Compensation.Contracts = []string{"contractor"} }, wantPrefix: []string{"contract: contrato clt não aceito"}},
		{name: "contract case-insensitive", job: func(j *model.Job) { j.ContractType = "Contractor" }},
		{name: "contract not set passes", job: func(j *model.Job) { j.ContractType = "" }, prof: func(p *profile.Profile) { p.Compensation.Contracts = []string{"clt"} }},
		{name: "contracts empty passes", job: func(j *model.Job) { j.ContractType = "pj" }, prof: func(p *profile.Profile) { p.Compensation.Contracts = nil }},
		{name: "timezone too far", job: func(j *model.Job) { j.Tags = []string{"tz:-9"} }, prof: saoPaulo, wantPrefix: []string{"timezone: fuso UTC-9 está a 6h do seu (máx. 5h)"}},
		{name: "timezone far east", job: func(j *model.Job) { j.Tags = []string{"tz:5.5"} }, prof: saoPaulo, wantPrefix: []string{"timezone: fuso UTC+5.5 está a 8.5h do seu (máx. 5h)"}},
		{name: "timezone within", job: func(j *model.Job) { j.Tags = []string{"tz:1"} }, prof: saoPaulo},
		{name: "timezone malformed ignored", job: func(j *model.Job) { j.Tags = []string{"tz:abc", "tz:NaN", "tz:"} }, prof: saoPaulo},
		{name: "timezone limit off", job: func(j *model.Job) { j.Tags = []string{"tz:9"} }, prof: func(p *profile.Profile) { p.Location.MaxTZDiffHours = 0 }},
		{name: "timezone bad zone falls back to -3", job: func(j *model.Job) { j.Tags = []string{"tz:-9"} }, prof: func(p *profile.Profile) {
			p.Location.Timezone = "Nowhere/Land"
			p.Location.MaxTZDiffHours = 5
		}, wantPrefix: []string{"timezone: "}},
		{name: "timezone empty zone falls back to -3", job: func(j *model.Job) { j.Tags = []string{"tz:2"} }, prof: func(p *profile.Profile) {
			p.Location.Timezone = ""
			p.Location.MaxTZDiffHours = 5
		}},
		{name: "timezone utc user", job: func(j *model.Job) { j.Tags = []string{"tz:-8"} }, prof: func(p *profile.Profile) {
			p.Location.Timezone = "UTC"
			p.Location.MaxTZDiffHours = 4
		}, wantPrefix: []string{"timezone: "}},
		{name: "company blocked by id", prof: func(p *profile.Profile) { p.Companies.Blocked = []string{"ACME"} }, wantPrefix: []string{"company: empresa bloqueada"}},
		{name: "company blocked by name", job: func(j *model.Job) { j.CompanyID = "x"; j.Company = "Acme Inc" }, prof: func(p *profile.Profile) { p.Companies.Blocked = []string{"acme inc"} }, wantPrefix: []string{"company: empresa bloqueada"}},
		{name: "multiple fails in stable order", job: func(j *model.Job) {
			j.BrazilEligible = model.EligibleNo
			j.SalaryMaxUSDYear = 1000
			j.Seniority = model.SeniorityStaff
		}, prof: func(p *profile.Profile) { p.Companies.Blocked = []string{"acme"} },
			wantPrefix: []string{"eligibility: ", "salary: ", "seniority: ", "company: "}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := loadExampleProfile(t)
			j := exampleJob()
			if tt.prof != nil {
				tt.prof(p)
			}
			if tt.job != nil {
				tt.job(&j)
			}
			s := Fit(j, p, profile.DefaultConfig())
			if len(s.HardFilterFails) != len(tt.wantPrefix) {
				t.Fatalf("fails = %q, want prefixes %q", s.HardFilterFails, tt.wantPrefix)
			}
			for i, pre := range tt.wantPrefix {
				if !strings.HasPrefix(s.HardFilterFails[i], pre) {
					t.Errorf("fail[%d] = %q, want prefix %q", i, s.HardFilterFails[i], pre)
				}
			}
			if s.Passed() != (len(tt.wantPrefix) == 0) {
				t.Errorf("Passed() = %v", s.Passed())
			}
			if s.VerifyLocation != tt.wantVerify {
				t.Errorf("VerifyLocation = %v", s.VerifyLocation)
			}
			if s.Fit == 0 {
				t.Errorf("fit should still be computed, got 0")
			}
		})
	}
}

func TestTimezoneUsesCurrentOffset(t *testing.T) {
	// New York is UTC-5 in January and UTC-4 in July.
	defer func(f func() time.Time) { now = f }(now)
	p := &profile.Profile{}
	p.Location.Timezone = "America/New_York"
	p.Location.MaxTZDiffHours = 4.5
	j := model.Job{Title: "Software Engineer", BrazilEligible: model.EligibleYes, Tags: []string{"tz:0"}}

	now = func() time.Time { return time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC) }
	if s := Fit(j, p, profile.DefaultConfig()); s.Passed() {
		t.Errorf("January: want timezone fail, got pass")
	}
	now = func() time.Time { return time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC) }
	if s := Fit(j, p, profile.DefaultConfig()); !s.Passed() {
		t.Errorf("July: want pass, got %v", s.HardFilterFails)
	}
}

func TestSkillsSubscore(t *testing.T) {
	p := &profile.Profile{Skills: map[string]profile.Skill{
		"go": {Level: 3}, "kubernetes": {Level: 2}, "kafka": {Level: 1}, "bad": {Level: 7},
	}}
	tests := []struct {
		name          string
		req, nice     []string
		want          float64
		matched, weak []string
		missing       []string
	}{
		{name: "no skills neutral", want: 0.5},
		{name: "only required uses full weight", req: []string{"go", "kafka"}, want: (1 + 1.0/3) / 2, matched: []string{"go"}, weak: []string{"kafka"}},
		{name: "only nice uses full weight", nice: []string{"kubernetes", "rust"}, want: (2.0 / 3) / 2, matched: []string{"kubernetes"}, missing: []string{"rust"}},
		{name: "both", req: []string{"go"}, nice: []string{"rust"}, want: 0.8, matched: []string{"go"}, missing: []string{"rust"}},
		{name: "all missing", req: []string{"rust", "elixir"}, want: 0, missing: []string{"rust", "elixir"}},
		{name: "case-insensitive lookup", req: []string{"Go"}, want: 1, matched: []string{"Go"}},
		{name: "duplicates listed once", req: []string{"go"}, nice: []string{"go"}, want: 1, matched: []string{"go"}},
		{name: "level clamped to 3", req: []string{"bad"}, want: 1, matched: []string{"bad"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := skillsScore(model.Job{SkillsRequired: tt.req, SkillsNice: tt.nice}, p)
			if !near(r.value, tt.want) {
				t.Errorf("value = %v, want %v", r.value, tt.want)
			}
			if !slices.Equal(r.matched, tt.matched) || !slices.Equal(r.weak, tt.weak) || !slices.Equal(r.missing, tt.missing) {
				t.Errorf("matched=%v weak=%v missing=%v", r.matched, r.weak, r.missing)
			}
			if r.detail == "" {
				t.Error("empty detail")
			}
		})
	}
}

func TestFamilySubscore(t *testing.T) {
	p := &profile.Profile{TargetFamilies: map[string]float64{"platform": 1, "backend": 0.6}}
	tests := []struct {
		family string
		want   float64
	}{{"platform", 1}, {"backend", 0.6}, {"frontend", 0}, {"", 0}}
	for _, tt := range tests {
		got, detail := familyScore(model.Job{Family: tt.family}, p)
		if got != tt.want || detail == "" {
			t.Errorf("family %q = %v (%q), want %v", tt.family, got, detail, tt.want)
		}
	}
}

func TestGoalsSubscore(t *testing.T) {
	tests := []struct {
		name  string
		goals map[string]float64
		job   model.Job
		want  float64
		met   []string
	}{
		{name: "no goals neutral", want: 0.5},
		{name: "zero weights neutral", goals: map[string]float64{"usd_pay": 0}, want: 0.5},
		{name: "international met without hq:BR", goals: map[string]float64{"international_company": 1}, want: 1, met: []string{"international_company"}},
		{name: "international unmet with hq:BR", goals: map[string]float64{"international_company": 1}, job: model.Job{Tags: []string{"hq:BR"}}, want: 0},
		{name: "usd by currency", goals: map[string]float64{"usd_pay": 1}, job: model.Job{Currency: "USD"}, want: 1, met: []string{"usd_pay"}},
		{name: "usd by contractor", goals: map[string]float64{"usd_pay": 1}, job: model.Job{ContractType: "contractor"}, want: 1, met: []string{"usd_pay"}},
		{name: "usd by eor", goals: map[string]float64{"usd_pay": 1}, job: model.Job{ContractType: "eor"}, want: 1, met: []string{"usd_pay"}},
		{name: "usd unmet for BRL clt", goals: map[string]float64{"usd_pay": 1}, job: model.Job{Currency: "BRL", ContractType: "clt"}, want: 0},
		{name: "early stage tag", goals: map[string]float64{"early_stage": 1}, job: model.Job{Tags: []string{"early-stage"}}, want: 1, met: []string{"early_stage"}},
		{name: "web3 tag", goals: map[string]float64{"web3_infra": 1}, job: model.Job{Tags: []string{"web3"}}, want: 1, met: []string{"web3_infra"}},
		{name: "web3 family", goals: map[string]float64{"web3_infra": 1}, job: model.Job{Family: "web3"}, want: 1, met: []string{"web3_infra"}},
		{name: "open source tag", goals: map[string]float64{"open_source": 1}, job: model.Job{Tags: []string{"open-source"}}, want: 1, met: []string{"open_source"}},
		{name: "unknown goal unmet", goals: map[string]float64{"remote_first": 1, "open_source": 1}, job: model.Job{Tags: []string{"open-source"}}, want: 0.5, met: []string{"open_source"}},
		{name: "weighted average", goals: map[string]float64{"early_stage": 0.3, "open_source": 0.1}, job: model.Job{Tags: []string{"open-source"}}, want: 0.25, met: []string{"open_source"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := goalsScore(tt.job, &profile.Profile{Goals: tt.goals})
			if !near(r.value, tt.want) {
				t.Errorf("value = %v, want %v", r.value, tt.want)
			}
			if !slices.Equal(r.met, tt.met) {
				t.Errorf("met = %v, want %v", r.met, tt.met)
			}
			if len(r.met)+len(r.unmet) != len(tt.goals) {
				t.Errorf("met+unmet = %d, want %d", len(r.met)+len(r.unmet), len(tt.goals))
			}
		})
	}
}

func TestSenioritySubscore(t *testing.T) {
	tests := []struct {
		current, job model.Seniority
		want         float64
	}{
		{model.SeniorityMid, model.SeniorityMid, 1.0},
		{model.SeniorityJunior, model.SeniorityMid, 0.7},
		{model.SeniorityMid, model.SeniorityJunior, 0.5},
		{model.SeniorityJunior, model.SenioritySenior, 0.2},
		{model.SenioritySenior, model.SeniorityIntern, 0.2},
		{model.SeniorityMid, "", 0.5},
		{model.SeniorityMid, "principal", 0.5},
		{"", model.SeniorityMid, 0.5},
	}
	for _, tt := range tests {
		p := &profile.Profile{}
		p.Seniority.Current = tt.current
		got, detail := seniorityScore(model.Job{Seniority: tt.job}, p)
		if got != tt.want || detail == "" {
			t.Errorf("current=%q job=%q: %v (%q), want %v", tt.current, tt.job, got, detail, tt.want)
		}
	}
}

func TestCompensationSubscore(t *testing.T) {
	tests := []struct {
		name  string
		max   int
		floor float64
		want  float64
	}{
		{"not informed", 0, 36000, 0.5},
		{"no floor", 50000, 0, 1},
		{"well above", 100000, 36000, 1},
		{"partially above", 45000, 36000, 0.25},
		{"at floor", 36000, 36000, 0},
		{"below floor", 20000, 36000, 0},
	}
	for _, tt := range tests {
		got, detail := compensationScore(model.Job{SalaryMaxUSDYear: tt.max}, tt.floor)
		if !near(got, tt.want) || detail == "" {
			t.Errorf("%s: %v (%q), want %v", tt.name, got, detail, tt.want)
		}
	}
}

func TestFitWeightsAndEdges(t *testing.T) {
	t.Run("custom weights", func(t *testing.T) {
		cfg := profile.DefaultConfig()
		cfg.Weights = profile.Weights{Family: 1}
		s := Fit(exampleJob(), loadExampleProfile(t), cfg)
		if s.Fit != 100 {
			t.Errorf("fit = %d, want 100", s.Fit)
		}
		if c := comp(t, s, ComponentSkills); c.Weight != 0 || c.Weighted != 0 {
			t.Errorf("skills component = %+v", c)
		}
	})
	t.Run("zero weights fall back to defaults", func(t *testing.T) {
		cfg := profile.DefaultConfig()
		cfg.Weights = profile.Weights{}
		if s := Fit(exampleJob(), loadExampleProfile(t), cfg); s.Fit != 74 {
			t.Errorf("fit = %d, want 74", s.Fit)
		}
	})
	t.Run("nil profile", func(t *testing.T) {
		s := Fit(exampleJob(), nil, profile.DefaultConfig())
		// skills 0, family 0, goals 0.5, seniority 0.5, compensation 1 (no floor)
		if s.Fit != 25 {
			t.Errorf("fit = %d, want 25", s.Fit)
		}
		if !s.Passed() {
			t.Errorf("fails = %v", s.HardFilterFails)
		}
	})
	t.Run("empty job", func(t *testing.T) {
		s := Fit(model.Job{ID: "x"}, loadExampleProfile(t), profile.DefaultConfig())
		// No title: not recognizably an engineering role.
		if s.JobID != "x" || !s.VerifyLocation || len(s.HardFilterFails) != 1 || !strings.HasPrefix(s.HardFilterFails[0], FilterRole) {
			t.Errorf("score = %+v", s)
		}
		// skills .5, family 0, goals 1/3.6 (only international), seniority .5, comp .5
		want := int(math.Round(100 * (0.4*0.5 + 0.2*(1.0/3.6) + 0.1*0.5 + 0.1*0.5)))
		if s.Fit != want {
			t.Errorf("fit = %d, want %d", s.Fit, want)
		}
	})
	t.Run("summary single unmet goal", func(t *testing.T) {
		p := &profile.Profile{Goals: map[string]float64{"web3_infra": 1}}
		s := Fit(model.Job{}, p, profile.DefaultConfig())
		if s.Breakdown.Summary != "Meta não atendida: web3 infra." {
			t.Errorf("summary = %q", s.Breakdown.Summary)
		}
	})
	t.Run("summary empty", func(t *testing.T) {
		if s := Fit(model.Job{}, nil, profile.DefaultConfig()); s.Breakdown.Summary != "" {
			t.Errorf("summary = %q", s.Breakdown.Summary)
		}
	})
}

func TestRoleFamilyAndExperienceFilters(t *testing.T) {
	p := loadExampleProfile(t) // targets platform, infra, devtools, backend, data
	cfg := profile.DefaultConfig()
	fails := func(j model.Job) []string {
		j.BrazilEligible = model.EligibleYes
		return Fit(j, p, cfg).HardFilterFails
	}
	has := func(fs []string, prefix string) bool {
		return slices.ContainsFunc(fs, func(f string) bool { return strings.HasPrefix(f, prefix+":") })
	}
	for _, title := range []string{"Legislative Counsel", "Strategic Growth Executive", "Account Executive", "Sales Engineer"} {
		if f := fails(model.Job{Title: title}); !has(f, FilterRole) {
			t.Errorf("%q: fails = %v, want role", title, f)
		}
	}
	if f := fails(model.Job{Title: "Senior Frontend Engineer", Family: model.FamilyFrontend}); !has(f, FilterFamily) {
		t.Errorf("frontend not targeted: fails = %v", f)
	}
	// A job stored without family gets it from the current rules.
	s := Fit(model.Job{Title: "Software Engineer, Compute", BrazilEligible: model.EligibleYes}, p, cfg)
	if !s.Passed() || comp(t, s, ComponentFamily).Value != p.TargetFamilies[model.FamilyBackend] {
		t.Errorf("generic software engineer: %+v", s)
	}

	j := model.Job{Title: "Platform Engineer", Description: "You have 8+ years of experience with Go."}
	p.YearsExperience = 5
	if f := fails(j); !has(f, FilterExperience) {
		t.Errorf("8 years asked, 5 had: fails = %v", f)
	}
	p.YearsExperience = 6 // within the slack
	if f := fails(j); has(f, FilterExperience) {
		t.Errorf("8 years asked, 6 had: fails = %v", f)
	}
	p.YearsExperience = 0 // not informed: no filter
	if f := fails(j); has(f, FilterExperience) {
		t.Errorf("years not informed: fails = %v", f)
	}
}
