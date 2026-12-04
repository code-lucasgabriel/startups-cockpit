package rounds

import (
	"net/url"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestDraft(t *testing.T) {
	p := &profile.Profile{Name: "Ana Lima Souza", YearsExperience: 6,
		Links: map[string]string{"linkedin": "https://www.linkedin.com/in/ana/", "github": "https://github.com/ana"},
		Skills: map[string]profile.Skill{"go": {Level: 3, Years: 5}, "kubernetes": {Level: 2, Years: 3},
			"postgres": {Level: 2, Years: 4}, "react": {Level: 1}},
		Pitch: profile.Pitch{Name: "Ana Lima", Title: "engenheira de plataforma/backend", Company: "Acme",
			Stack:      []string{"Go", "Kubernetes", "Kafka"},
			Highlights: []string{"Reduzi em 48% o tráfego de Kafka.", " ", "Cortei 79% do custo do Postgres."}}}
	st := model.Startup{Name: "Vereda", Stage: StageSeed, Amount: "R$ 30 milhões", Investors: []string{"Kaszek"}}
	subject, body := Draft(st, p)
	if subject != "Engenheira de plataforma/backend na Vereda - Ana (Acme)" {
		t.Errorf("subject = %q", subject)
	}
	want := "Olá!\n\n" +
		"Tenho acompanhado a Vereda e achei muito massa o que vocês estão construindo. " +
		"Não encontrei vagas abertas no site, mas queria me apresentar para o time de engenharia :)\n\n" +
		"Sou Ana Lima, engenheira de plataforma/backend na Acme. Trabalho principalmente com Go, Kubernetes e Kafka. " +
		"Algumas coisas que entreguei por lá:\n\n" +
		"• Reduzi em 48% o tráfego de Kafka.\n• Cortei 79% do custo do Postgres.\n\n" +
		"Se fizer sentido, adoraria conversar 15 minutos sobre onde posso ajudar.\n\n" +
		"LinkedIn: linkedin.com/in/ana\nGitHub: github.com/ana\n\nAna Lima Souza\n"
	if body != want {
		t.Errorf("body:\n%s\nwant:\n%s", body, want)
	}
	// The round, the years and begging for a referral stay out.
	for _, bad := range []string{"rodada", "Parabéns", "anos", "pessoa certa", "Abraço", "Kaszek"} {
		if strings.Contains(body, bad) {
			t.Errorf("body has %q", bad)
		}
	}

	st.CareersURL = "https://vereda.com.br/carreiras"
	if _, body = Draft(st, p); !strings.Contains(body, "construindo. Queria me apresentar para o time de engenharia :)") {
		t.Errorf("with a careers page:\n%s", body)
	}

	// Without a pitch: first name, strongest skills, no highlights.
	_, body = Draft(st, &profile.Profile{Name: "Bia Reis", Skills: map[string]profile.Skill{"distributed-systems": {Level: 3}, "datadog": {Level: 2}}})
	if !strings.Contains(body, "Sou Bia e trabalho com engenharia de software. Trabalho principalmente com distributed systems e Datadog.\n\nSe fizer sentido") {
		t.Errorf("no pitch:\n%s", body)
	}

	subject, body = Draft(model.Startup{Name: "Khal"}, nil)
	if subject != "Engenharia de software na Khal" || !strings.Contains(body, "Trabalho com engenharia de software.\n\n") {
		t.Errorf("empty profile: %q\n%s", subject, body)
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
