package pipeline

import (
	"reflect"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

var fullVars = CoverVars{
	Company:    "Acme",
	Role:       "Platform Engineer",
	TopSkills:  []string{"Go", "Kubernetes", "PostgreSQL"},
	WhyCompany: "you build open infrastructure",
}

func TestDefaultTemplatesRender(t *testing.T) {
	if len(DefaultCoverLetters) != 3 {
		t.Fatalf("want 3 default templates, got %d", len(DefaultCoverLetters))
	}
	for name, tmpl := range DefaultCoverLetters {
		t.Run(name, func(t *testing.T) {
			for _, p := range []string{"{company}", "{role}", "{top_skills}", "{why_company}"} {
				if !strings.Contains(tmpl, p) {
					t.Errorf("template lacks %s", p)
				}
			}
			out, err := RenderCoverLetter(tmpl, fullVars)
			if err != nil {
				t.Fatal(err)
			}
			if strings.ContainsAny(out, "{}") {
				t.Errorf("leftover braces:\n%s", out)
			}
			for _, s := range []string{"Acme", "Platform Engineer", "Go, Kubernetes and PostgreSQL", "you build open infrastructure"} {
				if !strings.Contains(out, s) {
					t.Errorf("output lacks %q", s)
				}
			}
		})
	}
}

func TestRenderCoverLetter(t *testing.T) {
	tests := []struct {
		name    string
		tmpl    string
		vars    CoverVars
		want    string
		wantErr []string
	}{
		{"simple", "Hi {company}, {role}.", fullVars, "Hi Acme, Platform Engineer.", nil},
		{"repeated", "{company} {company}", fullVars, "Acme Acme", nil},
		{"non identifier braces kept", "a { } b {company}", fullVars, "a { } b Acme", nil},
		{"unused vars may be empty", "Hi {company}", CoverVars{Company: "Acme"}, "Hi Acme", nil},
		{"one skill", "{top_skills}", CoverVars{TopSkills: []string{"Go"}}, "Go", nil},
		{"two skills", "{top_skills}", CoverVars{TopSkills: []string{"Go", " ", "Rust"}}, "Go and Rust", nil},
		{"trims values", "[{role}]", CoverVars{Role: "  SRE "}, "[SRE]", nil},
		{"unknown listed", "{company} {salary} {name} {salary}", fullVars, "", []string{"unknown", "{salary}, {name}"}},
		{"unknown wins over missing", "{foo} {company}", CoverVars{}, "", []string{"unknown", "{foo}"}},
		{"missing listed", "{company} {role} {top_skills} {why_company}", CoverVars{Company: "Acme", TopSkills: []string{" "}, WhyCompany: "  "}, "", []string{"missing", "{role}, {top_skills}, {why_company}"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := RenderCoverLetter(tt.tmpl, tt.vars)
			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("no error, got %q", got)
				}
				for _, w := range tt.wantErr {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("err %q lacks %q", err, w)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func testProfile() *profile.Profile {
	return &profile.Profile{Skills: map[string]profile.Skill{
		"go":         {Level: 3, Years: 2},
		"kubernetes": {Level: 2, Years: 1},
		"postgresql": {Level: 2, Years: 1},
		"terraform":  {Level: 1, Years: 0.5},
		"kafka":      {Level: 1, Years: 1},
		"rust":       {Level: 0},
	}}
}

func TestTopSkills(t *testing.T) {
	p := testProfile()
	tests := []struct {
		name string
		job  model.Job
		n    int
		want []string
	}{
		{
			"level desc then name, zero and unknown dropped, deduped",
			model.Job{SkillsRequired: []string{"terraform", "postgresql", "go", "rust", "kubernetes", "go", "java"}, SkillsNice: []string{"kafka"}},
			0,
			[]string{"go", "kubernetes", "postgresql", "terraform"},
		},
		{"limit", model.Job{SkillsRequired: []string{"terraform", "postgresql", "go", "kubernetes"}}, 2, []string{"go", "kubernetes"}},
		{"nice fallback", model.Job{SkillsNice: []string{"kafka", "terraform", "rust"}}, 3, []string{"kafka", "terraform"}},
		{"nothing matches", model.Job{SkillsRequired: []string{"java"}}, 3, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TopSkills(tt.job, p, tt.n); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
	if TopSkills(model.Job{SkillsRequired: []string{"go"}}, nil, 3) != nil {
		t.Error("nil profile should give nil")
	}
}

func TestApplicationKit(t *testing.T) {
	j := model.Job{
		Title:            "Platform Engineer",
		Company:          "Acme",
		URL:              "https://jobs.ashbyhq.com/acme/3f2c",
		Family:           "platform",
		Seniority:        "mid",
		ContractType:     "contractor",
		Location:         "Remote (Americas)",
		SalaryMinUSDYear: 70000,
		SalaryMaxUSDYear: 100000,
		SkillsRequired:   []string{"go", "kubernetes", "postgresql", "terraform"},
	}
	links := map[string]string{"linkedin": "https://linkedin.com/in/x", "github": " https://github.com/x ", "portfolio": ""}
	want := `Platform Engineer at Acme
https://jobs.ashbyhq.com/acme/3f2c

Summary
- Seniority: mid
- Area: platform
- Contract: contractor
- Location: Remote (Americas)
- Salary: USD 70000–100000/year
- My matching skills: go, kubernetes, postgresql, terraform

Links
- github: https://github.com/x
- linkedin: https://linkedin.com/in/x
`
	if got := ApplicationKit(j, testProfile(), links); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestApplicationKitMinimal(t *testing.T) {
	tests := []struct {
		name string
		job  model.Job
		want string
	}{
		{"title only", model.Job{Title: "SRE"}, "SRE\n"},
		{"min salary", model.Job{Title: "SRE", SalaryMinUSDYear: 50000}, "SRE\n\nSummary\n- Salary: from USD 50000/year\n"},
		{"max salary", model.Job{Title: "SRE", SalaryMaxUSDYear: 90000}, "SRE\n\nSummary\n- Salary: up to USD 90000/year\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ApplicationKit(tt.job, nil, nil); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
