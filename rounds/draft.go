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

// Draft writes the first email to a startup: short, warm, and built on what
// the person has shipped, not on asking. It says the person likes what the
// startup is building, introduces them from the profile's pitch, lists their
// highlights and asks for a 15-minute talk. The user edits and sends it; the
// cockpit never sends it.
func Draft(st model.Startup, p *profile.Profile) (subject, body string) {
	if p == nil {
		p = &profile.Profile{}
	}
	pt := p.Pitch
	first, _, _ := strings.Cut(strings.TrimSpace(p.Name), " ")
	title := strings.TrimSpace(pt.Title)
	company := strings.TrimSpace(pt.Company)

	subject = "Engenharia de software na " + st.Name
	if title != "" {
		subject = upperFirst(title) + " na " + st.Name
	}
	if first != "" {
		subject += " - " + first
		if company != "" {
			subject += " (" + company + ")"
		}
	}

	var b strings.Builder
	b.WriteString("Olá!\n\n")
	fmt.Fprintf(&b, "Tenho acompanhado a %s e achei muito massa o que vocês estão construindo. ", st.Name)
	if st.CareersURL == "" && st.ATS == "" {
		b.WriteString("Não encontrei vagas abertas no site, mas queria me apresentar para o time de engenharia :)\n\n")
	} else {
		b.WriteString("Queria me apresentar para o time de engenharia :)\n\n")
	}

	name := strings.TrimSpace(pt.Name)
	if name == "" {
		name = first
	}
	var who string
	switch {
	case name != "" && title != "":
		who = "Sou " + name + ", " + title
	case name != "":
		who = "Sou " + name + " e trabalho com engenharia de software"
	case title != "":
		who = "Sou " + title
	default:
		who = "Trabalho com engenharia de software"
	}
	if company != "" {
		who += " na " + company
	}
	b.WriteString(who + ".")
	stack := pt.Stack
	if len(stack) == 0 {
		stack = topSkills(p, 4)
	}
	if len(stack) > 0 {
		b.WriteString(" Trabalho principalmente com " + joinPT(stack) + ".")
	}
	var highlights []string
	for _, h := range pt.Highlights {
		if h = strings.TrimSpace(h); h != "" {
			highlights = append(highlights, h)
		}
	}
	if len(highlights) > 0 {
		if company != "" {
			b.WriteString(" Algumas coisas que entreguei por lá:\n\n")
		} else {
			b.WriteString(" Algumas coisas que entreguei:\n\n")
		}
		for _, h := range highlights {
			b.WriteString("• " + h + "\n")
		}
		b.WriteString("\n")
	} else {
		b.WriteString("\n\n")
	}

	b.WriteString("Se fizer sentido, adoraria conversar 15 minutos sobre onde posso ajudar.\n\n")

	links := false
	for _, k := range []string{"linkedin", "github", "portfolio", "cv"} {
		if v := strings.TrimSpace(p.Links[k]); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", linkLabel(k), shortURL(v))
			links = true
		}
	}
	if full := strings.TrimSpace(p.Name); full != "" {
		if links {
			b.WriteString("\n")
		}
		b.WriteString(full + "\n")
	}
	return subject, b.String()
}

// shortURL writes a link the way people type it: "linkedin.com/in/ana".
func shortURL(u string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.TrimSuffix(strings.TrimPrefix(s, "www."), "/")
}

func upperFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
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
