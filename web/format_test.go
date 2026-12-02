package web

import (
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestFmtNumbers(t *testing.T) {
	ints := map[int64]string{0: "0", 7: "7", 999: "999", 1000: "1.000", 120000: "120.000", 1234567: "1.234.567", -4500: "-4.500"}
	for in, want := range ints {
		if got := fmtInt(in); got != want {
			t.Errorf("fmtInt(%d) = %q, want %q", in, got, want)
		}
	}
	decs := []struct {
		f    float64
		n    int
		want string
	}{
		{5, 2, "5,00"}, {15000, 2, "15.000,00"}, {0.355, 1, "0,4"}, {-1234.5, 1, "-1.234,5"}, {42.4, 0, "42"},
	}
	for _, c := range decs {
		if got := fmtDec(c.f, c.n); got != c.want {
			t.Errorf("fmtDec(%v, %d) = %q, want %q", c.f, c.n, got, c.want)
		}
	}
	if got := fmtPct(0.354); got != "35%" {
		t.Errorf("fmtPct = %q", got)
	}
	usd := []struct {
		lo, hi int
		want   string
	}{
		{60000, 80000, "US$ 60.000–80.000/ano"}, {60000, 60000, "US$ 60.000/ano"}, {50000, 0, "US$ 50.000/ano"},
		{0, 90000, "até US$ 90.000/ano"}, {0, 0, ""},
	}
	for _, c := range usd {
		if got := fmtUSDRange(c.lo, c.hi); got != c.want {
			t.Errorf("fmtUSDRange(%d, %d) = %q, want %q", c.lo, c.hi, got, c.want)
		}
	}
	if got := fmtDurDays(36 * time.Hour); got != "1,5 dias" {
		t.Errorf("fmtDurDays = %q", got)
	}
	if got := fmtDurDays(24 * time.Hour); got != "1 dia" {
		t.Errorf("fmtDurDays(1d) = %q", got)
	}
}

func TestDatesUseNowLocation(t *testing.T) {
	s := &server{d: Deps{Now: func() time.Time { return testNow }}}
	// 01:30 UTC on Dec 2 is still Dec 1 in BRT.
	late := time.Date(2026, 12, 2, 1, 30, 0, 0, time.UTC)
	if got := s.fmtDate(late); got != "01/12/2026" {
		t.Errorf("fmtDate = %q", got)
	}
	if got := s.fmtDateTime(late); got != "01/12/2026 22:30" {
		t.Errorf("fmtDateTime = %q", got)
	}
	cases := map[time.Time]string{
		testNow.Add(-time.Hour):     "hoje",
		late:                        "há 1 dia",
		testNow.AddDate(0, 0, -12):  "há 12 dias",
		testNow.Add(48 * time.Hour): "hoje",
		{}:                          "—",
	}
	for in, want := range cases {
		if got := s.ago(in); got != want {
			t.Errorf("ago(%v) = %q, want %q", in, got, want)
		}
	}
	if s.fmtDate(time.Time{}) != "—" || s.fmtDateTime(time.Time{}) != "—" {
		t.Error("zero time should render as a dash")
	}
}

func TestLabels(t *testing.T) {
	if stateLabel(model.StateInterviewing) != "Entrevistas" || stateLabel("") != "Sem candidatura" || stateLabel("x") != "x" {
		t.Error("stateLabel")
	}
	for s, want := range map[model.Seniority]string{
		model.SeniorityIntern: "estágio", model.SeniorityJunior: "júnior", model.SeniorityMid: "pleno",
		model.SenioritySenior: "sênior", model.SeniorityStaff: "staff", "": "—", "lead": "lead",
	} {
		if got := seniorityLabel(s); got != want {
			t.Errorf("seniorityLabel(%q) = %q", s, got)
		}
	}
	for _, c := range []string{"skills", "family", "goals", "seniority", "compensation"} {
		if componentLabel(c) == c {
			t.Errorf("componentLabel(%q) not translated", c)
		}
	}
	if componentLabel("other") != "other" {
		t.Error("unknown component should pass through")
	}
	s := &server{d: Deps{}}
	if s.trackName("system_design") != "system_design" {
		t.Error("trackName without tracks should fall back to the id")
	}
}

func TestParseAmount(t *testing.T) {
	ok := map[string]float64{
		"": 0, "3000": 3000, "3000.5": 3000.5, "12.500": 12500, "1.250.000": 1250000,
		"12.500,50": 12500.5, "12500,5": 12500.5, " US$ 4000 ": 4000, "R$ 9.000": 9000,
	}
	for in, want := range ok {
		got, valid := parseAmount(in)
		if !valid || got != want {
			t.Errorf("parseAmount(%q) = %v, %v; want %v", in, got, valid, want)
		}
	}
	for _, in := range []string{"abc", "-5", "1e12", "1,2,3"} {
		if _, valid := parseAmount(in); valid {
			t.Errorf("parseAmount(%q) should be invalid", in)
		}
	}
}

func TestSafeBack(t *testing.T) {
	const def = "/def"
	cases := map[string]string{
		"":                      def,
		"/":                     "/",
		"/?min_fit=70":          "/?min_fit=70",
		"/pipeline":             "/pipeline",
		"//evil.example":        def,
		"/\\evil.example":       def,
		"https://evil.example/": def,
		"pipeline":              def,
		"/%zz":                  def,
	}
	for in, want := range cases {
		if got := safeBack(in, def); got != want {
			t.Errorf("safeBack(%q) = %q, want %q", in, got, want)
		}
	}
}
