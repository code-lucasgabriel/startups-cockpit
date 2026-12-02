package rounds

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// StageLabel names a stage as the headlines do.
func StageLabel(stage string) string {
	switch stage {
	case StagePreSeed:
		return "pré-seed"
	case StageSeed:
		return "seed"
	case StageSeriesA:
		return "série A"
	}
	return ""
}

// Draft writes the first email to a startup that just raised: it mentions
// the round, says who the person is from the profile, and asks for a short
// talk or for the right person. The user edits and sends it; the cockpit
// never sends it.
func Draft(st model.Startup, p *profile.Profile) (subject, body string) {
	if p == nil {
		p = &profile.Profile{}
	}
	subject = "Engenharia de software na " + st.Name

	var b strings.Builder
	fmt.Fprintf(&b, "Olá, time da %s!\n\n", st.Name)

	round := "uma rodada"
	if l := StageLabel(st.Stage); l != "" {
		round = "a rodada " + l
	}
	if st.Amount != "" {
		round += " de " + st.Amount
	}
	if len(st.Investors) > 0 {
		round += " com " + joinPT(st.Investors)
	}
	fmt.Fprintf(&b, "Vi que vocês fecharam %s. Parabéns! Imagino que o time de tecnologia vá crescer, e eu gostaria de fazer parte dele.\n\n", round)

	who := "Trabalho com engenharia de software"
	if name := strings.TrimSpace(p.Name); name != "" {
		who = "Sou " + name + " e trabalho com engenharia de software"
	}
	if p.YearsExperience > 0 {
		who += " há " + yearsPT(p.YearsExperience)
	}
	if skills := topSkills(p, 4); len(skills) > 0 {
		who += ", principalmente com " + joinPT(skills)
	}
	b.WriteString(who + ".\n\n")

	b.WriteString("Se fizer sentido, adoraria conversar 15 minutos sobre onde posso ajudar. Se você não for a pessoa certa, poderia me indicar quem cuida das contratações de engenharia?\n\n")

	for _, k := range []string{"linkedin", "github", "portfolio", "cv"} {
		if v := strings.TrimSpace(p.Links[k]); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", linkLabel(k), v)
		}
	}
	b.WriteString("\nAbraço,\n")
	if name := strings.TrimSpace(p.Name); name != "" {
		b.WriteString(name + "\n")
	}
	return subject, b.String()
}

// MailTo is a mailto: link that opens the draft in the user's mail app.
func MailTo(to, subject, body string) string {
	esc := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
	return "mailto:" + to + "?subject=" + esc(subject) + "&body=" + esc(body)
}

func linkLabel(k string) string {
	switch k {
	case "linkedin":
		return "LinkedIn"
	case "github":
		return "GitHub"
	case "portfolio":
		return "Portfólio"
	case "cv":
		return "CV"
	}
	return k
}

// topSkills returns the person's strongest skills: highest level, then most
// years, then name.
func topSkills(p *profile.Profile, n int) []string {
	type sk struct {
		name  string
		level int
		years float64
	}
	var all []sk
	for name, s := range p.Skills {
		if s.Level >= 2 {
			all = append(all, sk{name, s.Level, s.Years})
		}
	}
	slices.SortFunc(all, func(a, b sk) int {
		if c := cmp.Compare(b.level, a.level); c != 0 {
			return c
		}
		if c := cmp.Compare(b.years, a.years); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	var out []string
	for i := 0; i < len(all) && i < n; i++ {
		out = append(out, skillName(all[i].name))
	}
	return out
}

// skillName writes well-known skills the way people do.
func skillName(s string) string {
	known := map[string]string{
		"go": "Go", "golang": "Go", "python": "Python", "java": "Java", "kotlin": "Kotlin", "typescript": "TypeScript",
		"javascript": "JavaScript", "react": "React", "node": "Node.js", "nodejs": "Node.js", "kubernetes": "Kubernetes",
		"aws": "AWS", "gcp": "GCP", "azure": "Azure", "postgres": "PostgreSQL", "postgresql": "PostgreSQL", "sql": "SQL",
		"docker": "Docker", "terraform": "Terraform", "rust": "Rust", "ruby": "Ruby", "rails": "Rails", "c#": "C#",
		"swift": "Swift", "kafka": "Kafka", "redis": "Redis", "graphql": "GraphQL", "php": "PHP", "scala": "Scala",
		"datadog": "Datadog", "flux": "Flux", "grpc": "gRPC", "argocd": "Argo CD", "helm": "Helm", "linux": "Linux",
		"prometheus": "Prometheus", "grafana": "Grafana", "elixir": "Elixir", "django": "Django", "fastapi": "FastAPI",
		"nextjs": "Next.js", "vue": "Vue", "angular": "Angular", "flutter": "Flutter", "spark": "Spark", "dbt": "dbt",
	}
	if v, ok := known[strings.ToLower(s)]; ok {
		return v
	}
	return strings.ReplaceAll(s, "-", " ") // "distributed-systems" → "distributed systems"
}

func yearsPT(y float64) string {
	if y == float64(int(y)) {
		if y == 1 {
			return "1 ano"
		}
		return fmt.Sprintf("%d anos", int(y))
	}
	return strings.Replace(fmt.Sprintf("%.1f anos", y), ".", ",", 1)
}

// joinPT joins a list the Portuguese way: "a, b e c".
func joinPT(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " e " + list[len(list)-1]
}
