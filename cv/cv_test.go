package cv

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

const sampleCV = `Maria Souza
Senior Platform Engineer
linkedin.com/in/maria-souza · github.com/msouza

Experience
Acme — Platform Engineer, 2019 – present
- Built Go services on Kubernetes and PostgreSQL
- Ran Terraform for AWS infrastructure
Globex — Backend Developer, 2016 – 2019
- Python and Go APIs, Kubernetes deployments
- Kafka consumers in Go

Skills: Go, Kubernetes, Terraform, Python, Kafka
Let's go above and beyond.`

func TestAnalyzeSampleCV(t *testing.T) {
	s := Analyze(sampleCV, nil, now)
	if s.Name != "Maria Souza" {
		t.Errorf("name = %q", s.Name)
	}
	if s.Seniority != model.SenioritySenior {
		t.Errorf("seniority = %q, want senior from the headline", s.Seniority)
	}
	if s.Years != 10 {
		t.Errorf("years = %v, want 10 (2016 to 2026)", s.Years)
	}
	if s.Links["linkedin"] != "https://linkedin.com/in/maria-souza" || s.Links["github"] != "https://github.com/msouza" {
		t.Errorf("links = %v", s.Links)
	}
	got := map[string]SkillSuggestion{}
	for _, sk := range s.Skills {
		got[sk.Name] = sk
	}
	for name, want := range map[string]int{"go": 2, "kubernetes": 2, "terraform": 1, "python": 1, "kafka": 1, "postgresql": 1, "aws": 1} {
		if got[name].Level != want {
			t.Errorf("%s level = %d (mentions %d), want %d", name, got[name].Level, got[name].Mentions, want)
		}
	}
	// Most mentioned first.
	if s.Skills[0].Name != "go" {
		t.Errorf("first skill = %s, want go", s.Skills[0].Name)
	}
	if !slices.Contains(s.Families, model.FamilyPlatform) || !slices.Contains(s.Families, model.FamilyBackend) {
		t.Errorf("families = %v", s.Families)
	}
}

func TestYears(t *testing.T) {
	cases := []struct {
		text string
		want float64
	}{
		{"8+ years of experience", 8},
		{"3 anos de experiência com Go", 3},
		{"2015 - 2018\n2020 – atual", 11},
		{"2021 to 2023", 2},
		{"no dates here", 0},
		{"2030 - 2031", 0},                // future start ignored
		{"over 100 years old company", 0}, // not a career length
	}
	for _, c := range cases {
		if got := years(c.text, now); got != c.want {
			t.Errorf("years(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestSeniorityFromYears(t *testing.T) {
	cases := map[float64]model.Seniority{
		0: "", 0.5: model.SeniorityIntern, 2: model.SeniorityJunior, 4: model.SeniorityMid,
		6: model.SenioritySenior, 12: model.SeniorityStaff,
	}
	for yrs, want := range cases {
		if got := seniority([]string{"Maria Souza"}, yrs); got != want {
			t.Errorf("seniority(%v years) = %q, want %q", yrs, got, want)
		}
	}
}

func TestLevelFor(t *testing.T) {
	for n, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 2, 9: 2} {
		if got := levelFor(n); got != want {
			t.Errorf("levelFor(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestExtractTextPlain(t *testing.T) {
	got, err := ExtractText("cv.txt", []byte("  Maria\r\nGo  "))
	if err != nil || got != "Maria\nGo" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := ExtractText("cv.md", []byte("   ")); !errors.Is(err, ErrNoText) {
		t.Errorf("empty text: %v", err)
	}
	if _, err := ExtractText("cv.docx", []byte("x")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("docx: %v", err)
	}
	if _, err := ExtractText("cv.txt", []byte{0xff, 0xfe, 0x00}); err == nil {
		t.Error("invalid utf-8 should fail")
	}
	if _, err := ExtractText("cv.txt", make([]byte, MaxBytes+1)); err == nil {
		t.Error("oversized file should fail")
	}
}

func TestExtractTextPDF(t *testing.T) {
	data := minimalPDF("Senior Go Engineer", "Kubernetes and Terraform")
	got, err := ExtractText("CV.PDF", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Senior Go Engineer", "Kubernetes and Terraform"} {
		if !strings.Contains(got, want) {
			t.Errorf("pdf text %q lacks %q", got, want)
		}
	}
	s := Analyze(got, nil, now)
	if s.Seniority != model.SenioritySenior {
		t.Errorf("seniority from pdf = %q", s.Seniority)
	}
}

func TestExtractTextBadPDF(t *testing.T) {
	if _, err := ExtractText("cv.pdf", []byte("%PDF-1.4 garbage")); err == nil {
		t.Error("garbage pdf should fail")
	}
}

// minimalPDF builds a one-page PDF with one text line per argument, with a
// correct cross-reference table, so the test needs no binary fixture.
func minimalPDF(lines ...string) []byte {
	var content strings.Builder
	content.WriteString("BT /F1 12 Tf 72 720 Td 14 TL\n")
	for _, l := range lines {
		fmt.Fprintf(&content, "(%s) Tj T*\n", l)
	}
	content.WriteString("ET")
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return []byte(b.String())
}
