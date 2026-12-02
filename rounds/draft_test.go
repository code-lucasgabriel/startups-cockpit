package rounds

import (
	"net/url"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestDraft(t *testing.T) {
	p := &profile.Profile{Name: "Ana Lima", YearsExperience: 6,
		Links: map[string]string{"linkedin": "https://linkedin.com/in/ana", "github": "https://github.com/ana"},
		Skills: map[string]profile.Skill{"go": {Level: 3, Years: 5}, "kubernetes": {Level: 2, Years: 3},
			"postgres": {Level: 2, Years: 4}, "react": {Level: 1}}}
	st := model.Startup{Name: "Vereda", Stage: StageSeed, Amount: "R$ 30 milhões", Investors: []string{"Kaszek", "Canastra"}}
	subject, body := Draft(st, p)
	if subject != "Engenharia de software na Vereda" {
		t.Errorf("subject = %q", subject)
	}
	for _, want := range []string{
		"Olá, time da Vereda!",
		"fecharam a rodada seed de R$ 30 milhões com Kaszek e Canastra.",
		"Sou Ana Lima e trabalho com engenharia de software há 6 anos, principalmente com Go, PostgreSQL e Kubernetes.",
		"LinkedIn: https://linkedin.com/in/ana\nGitHub: https://github.com/ana\n",
		"Abraço,\nAna Lima\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
	_, body2 := Draft(st, &profile.Profile{Skills: map[string]profile.Skill{"distributed-systems": {Level: 3}, "datadog": {Level: 2}}})
	if !strings.Contains(body2, "principalmente com distributed systems e Datadog.") {
		t.Errorf("skill names:\n%s", body2)
	}
	if strings.Contains(body, "React") {
		t.Error("level-1 skills are not highlighted")
	}

	_, body = Draft(model.Startup{Name: "Khal"}, nil)
	if !strings.Contains(body, "fecharam uma rodada. Parabéns!") || !strings.Contains(body, "Trabalho com engenharia de software.") {
		t.Errorf("empty profile:\n%s", body)
	}
	_, body = Draft(model.Startup{Name: "X"}, &profile.Profile{YearsExperience: 1.5})
	if !strings.Contains(body, "há 1,5 anos.") {
		t.Errorf("years:\n%s", body)
	}
}

func TestMailTo(t *testing.T) {
	got := MailTo("vagas@vereda.com.br", "Oi & tchau", "linha 1\nlinha 2")
	u, err := url.Parse(got)
	if err != nil || u.Scheme != "mailto" || u.Opaque != "vagas@vereda.com.br" || strings.Contains(got, "+") {
		t.Fatalf("got %s (%v)", got, err)
	}
	if q := u.Query(); q.Get("subject") != "Oi & tchau" || q.Get("body") != "linha 1\nlinha 2" {
		t.Errorf("query = %v", q)
	}
}

func TestStageLabelAndJoin(t *testing.T) {
	if StageLabel(StagePreSeed) != "pré-seed" || StageLabel(StageSeriesA) != "série A" || StageLabel("x") != "" {
		t.Error("StageLabel wrong")
	}
	if joinPT(nil) != "" || joinPT([]string{"a"}) != "a" || joinPT([]string{"a", "b", "c"}) != "a, b e c" {
		t.Error("joinPT wrong")
	}
}
