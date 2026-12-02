package normalize

import (
	"reflect"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
)

func TestGoContextRule(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		// The language.
		{"We write our services in Go.", true},
		{"Experience with Go and Kubernetes", true},
		{"Strong Golang skills", true},
		{"golang", true},
		{"Go, Rust or Python", true},
		{"- Go", true},
		{"- Go (2+ years)", true},
		{"Go is our main language", true},
		{"Go/Kubernetes/Postgres", true},
		{"Stack: go, postgres, kafka", true},
		{"Languages: python, go", true},
		{"python, go and rust", true},
		{"Tech: Python | Go | Rust", true},
		{"Senior Go Engineer", true},
		{"Go Developer", true},
		{"Go-based microservices", true},
		{"We are migrating from Python to Go", true},
		{"backend in Java or Go", true},
		{"Languages: GO, JAVA", true},
		{"Proficiency in Go to build APIs", true},
		{"- Go in production", true},
		{"Go at scale (millions of rps)", true},
		{"- Go skills", true},
		{"Go in and fix things", false},

		// The verb and idioms.
		{"Our go-to-market team", false},
		{"Go to market with confidence", false},
		{"We go above and beyond for customers", false},
		{"Go above and beyond.", false},
		{"Let's go!", false},
		{"Let's Go build the future", false},
		{"Perfect for engineers on the go", false},
		{"Built for life on the Go", false},
		{"Be our go-to person for infra", false},
		{"You will be the Go-to person", false},
		{"Ready to go live next week", false},
		{"We go fast and ship daily", false},
		{"Go big or go home", false},
		{"Where do we go from here?", false},
		{"things that go wrong in production", false},
		{"GO TEAM", false},
		{"Google Cloud and Golang", true}, // only via golang
		{"Google Cloud", false},
		{"Edit go.mod files", false},
		{"Pokémon GO fans welcome", false},
		{"I will Go there", false},
	}
	d := dictionaries.MustLoad()
	for _, c := range cases {
		req, nice := ExtractSkills(c.text, d)
		got := contains(req, "go") || contains(nice, "go")
		if got != c.want {
			t.Errorf("go in %q = %v, want %v (req=%v)", c.text, got, c.want, req)
		}
	}
}

func TestExtractSkillsMatching(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"Experience with Kubernetes (k8s), Postgres and Kafka", []string{"kafka", "kubernetes", "postgresql"}},
		{"k8s, psql, Terraform", []string{"kubernetes", "postgresql", "terraform"}},
		{"React Native and TypeScript", []string{"react-native", "typescript"}},
		{"React, Node.js, Next.js", []string{"nextjs", "nodejs", "react"}},
		{"Respond and react to incidents", nil},
		{"C++ and C#", []string{"c#", "c++"}},
		{"JavaScript, not Java", []string{"java", "javascript"}},
		{"MySQL and NoSQL stores", []string{"mysql"}},
		{"SQL skills", []string{"sql"}},
		{"Trust and transparency", nil},
		{"AWS, GCP (Google Cloud) or Azure", []string{"aws", "azure", "gcp"}},
		{"We use Apache Spark and dbt", []string{"dbt", "spark"}},
		{"Spark joy in your team", []string{"spark"}}, // exact-case: capitalized still matches
		{"ideas that spark curiosity", nil},
		{"at the helm of the team", nil},
		{"Deploy with Helm and Argo CD", []string{"argocd", "helm"}},
		{"Solidity, Ethereum, EVM", []string{"ethereum", "evm", "solidity"}},
		{"OpenTelemetry (OTel), Prometheus, Grafana", []string{"grafana", "opentelemetry", "prometheus"}},
		{"CI/CD with GitHub Actions", []string{"ci-cd", "github-actions"}},
		{"iOS and Android", []string{"android", "ios"}},
		{"Build BIOS firmware", nil},
		{"Ruby on Rails and guard rails", []string{"rails"}},
		{"Python3 and pandas", []string{"pandas", "python"}},
		{"Kafka-based pipelines", []string{"kafka"}},
		{"asp.net and .NET Core", []string{"dotnet"}},
		{"REST APIs and gRPC", []string{"grpc", "rest"}},
		{"take a rest", nil},
		{"Distributed systems at scale", []string{"distributed-systems"}},
		{"@go and #rust hashtags", nil},
		{"ML/AI", []string{"machine-learning"}},
		{"500ml of water", nil},
		{"", nil},
	}
	d := dictionaries.MustLoad()
	for _, c := range cases {
		req, nice := ExtractSkills(c.text, d)
		if nice != nil {
			t.Errorf("ExtractSkills(%q) nice = %v, want none", c.text, nice)
		}
		if !reflect.DeepEqual(req, c.want) {
			t.Errorf("ExtractSkills(%q) = %v, want %v", c.text, req, c.want)
		}
	}
}

func TestExtractSkillsSections(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		req, nic []string
	}{
		{
			name: "no sections: everything required",
			text: "We build in Go on Kubernetes. Kafka for events.",
			req:  []string{"go", "kafka", "kubernetes"},
		},
		{
			name: "requirements and nice to have",
			text: "About the role\nYou will build services in Go.\n\nRequirements\n- 3+ years with Go\n- PostgreSQL\n\nNice to have\n- Kafka\n- Rust\n\nBenefits\n- Equity",
			req:  []string{"go", "postgresql"},
			nic:  []string{"kafka", "rust"},
		},
		{
			name: "markdown headings with colon content",
			text: "## What you'll need:\n* Kubernetes, Terraform\n## Bonus points:\n* Rust\n* eBPF",
			req:  []string{"kubernetes", "terraform"},
			nic:  []string{"ebpf", "rust"},
		},
		{
			name: "heading with inline list",
			text: "Must have: Go, Postgres\nNice to have: Kafka, Kubernetes",
			req:  []string{"go", "postgresql"},
			nic:  []string{"kafka", "kubernetes"},
		},
		{
			name: "nice section ends at next heading",
			text: "Nice-to-haves\n- Rust\nResponsibilities\n- Operate Kafka clusters",
			req:  []string{"kafka"},
			nic:  []string{"rust"},
		},
		{
			name: "inline plus marker",
			text: "Requirements\n- Go\n- Experience with Kafka is a plus\n- Terraform (plus)",
			req:  []string{"go"},
			nic:  []string{"kafka", "terraform"},
		},
		{
			name: "bullet bonus marks only itself",
			text: "Requirements\n- Bonus: Rust\n- Kubernetes",
			req:  []string{"kubernetes"},
			nic:  []string{"rust"},
		},
		{
			name: "bullet plus marks only itself",
			text: "Requirements\n- Plus: Rust\n- Kubernetes",
			req:  []string{"kubernetes"},
			nic:  []string{"rust"},
		},
		{
			name: "skill in both stays only in required",
			text: "Requirements\n- Go\n- Kafka\nNice to have\n- Kafka Streams\n- Go generics",
			req:  []string{"go", "kafka"},
		},
		{
			name: "portuguese sections",
			text: "Requisitos\n- Python\n- PostgreSQL\nDiferenciais\n- Kubernetes",
			req:  []string{"postgresql", "python"},
			nic:  []string{"kubernetes"},
		},
		{
			name: "plus sentence is not a heading",
			text: "Nice to have\n- Rust\nPlus, you'll work with Kubernetes daily",
			req:  nil,
			nic:  []string{"kubernetes", "rust"},
		},
		{
			name: "preferred qualifications",
			text: "Minimum qualifications:\n- Python\nPreferred qualifications:\n- Airflow",
			req:  []string{"python"},
			nic:  []string{"airflow"},
		},
	}
	d := dictionaries.MustLoad()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, nice := ExtractSkills(c.text, d)
			if !reflect.DeepEqual(req, c.req) || !reflect.DeepEqual(nice, c.nic) {
				t.Errorf("got req=%v nice=%v, want req=%v nice=%v", req, nice, c.req, c.nic)
			}
		})
	}
}

func TestExtractSkillsNilDicts(t *testing.T) {
	req, _ := ExtractSkills("Go and Terraform", nil)
	if !reflect.DeepEqual(req, []string{"go", "terraform"}) {
		t.Errorf("req = %v", req)
	}
}
