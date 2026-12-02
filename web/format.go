package web

import (
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/score"
)

// funcs are the template helpers. Formatting follows pt-BR: "." groups
// thousands and "," is the decimal separator. Dates use the location of
// Deps.Now, so tests with a fixed clock get fixed output.
func (s *server) funcs() template.FuncMap {
	return withGauges(template.FuncMap{
		"jobURL":        jobPath,
		"pct":           fmtPct,
		"pct100":        func(f float64) int { return int(math.Round(100 * clamp01(f))) },
		"pts":           func(f float64) string { return fmtDec(100*f, 1) },
		"dec":           fmtDec,
		"num":           func(f float64) string { return fmtInt(int64(math.Round(f))) },
		"usd":           fmtUSDRange,
		"date":          s.fmtDate,
		"datetime":      s.fmtDateTime,
		"ago":           s.ago,
		"stateLabel":    stateLabel,
		"seniority":     seniorityLabel,
		"component":     componentLabel,
		"decisionLabel": score.DecisionLabel,
		"decisionClass": func(d string) string { return "d-" + strings.ReplaceAll(d, "_", "-") },
		"trackName":     s.trackName,
		"join":          strings.Join,
		"durDays":       fmtDurDays,
		"dismissForm":   newDismissForm,
		"leadLabel":     leadLabel,
	})
}

func clamp01(f float64) float64 {
	if math.IsNaN(f) {
		return 0
	}
	return min(max(f, 0), 1)
}

// fmtPct renders a 0-1 share as a whole percentage: 0.35 → "35%".
func fmtPct(f float64) string {
	return strconv.Itoa(int(math.Round(100*f))) + "%"
}

// fmtDec renders f with n decimals and a decimal comma: 5.25 → "5,25".
func fmtDec(f float64, n int) string {
	s := strconv.FormatFloat(f, 'f', n, 64)
	intPart, frac, _ := strings.Cut(s, ".")
	neg := strings.HasPrefix(intPart, "-")
	intPart = strings.TrimPrefix(intPart, "-")
	v, _ := strconv.ParseInt(intPart, 10, 64)
	out := fmtInt(v)
	if neg {
		out = "-" + out
	}
	if frac != "" {
		out += "," + frac
	}
	return out
}

// fmtInt groups thousands with ".": 120000 → "120.000".
func fmtInt(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := strconv.FormatInt(v, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return sign + b.String()
}

// fmtUSDRange renders a job's yearly USD salary, "" when unknown.
func fmtUSDRange(lo, hi int) string {
	switch {
	case lo > 0 && hi > 0 && lo != hi:
		return fmt.Sprintf("US$ %s–%s/ano", fmtInt(int64(lo)), fmtInt(int64(hi)))
	case lo > 0:
		return fmt.Sprintf("US$ %s/ano", fmtInt(int64(lo)))
	case hi > 0:
		return fmt.Sprintf("até US$ %s/ano", fmtInt(int64(hi)))
	}
	return ""
}

func (s *server) loc() *time.Location { return s.now().Location() }

func (s *server) fmtDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(s.loc()).Format("02/01/2006")
}

func (s *server) fmtDateTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(s.loc()).Format("02/01/2006 15:04")
}

// daysSince counts whole calendar days between t and now, in now's
// location. Future times count as 0.
func (s *server) daysSince(t time.Time) int {
	now := s.now()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	y, m, d = t.In(now.Location()).Date()
	then := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return max(int(today.Sub(then).Hours()/24), 0)
}

// ago renders how long ago t was: "hoje", "há 1 dia", "há 12 dias".
func (s *server) ago(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	switch n := s.daysSince(t); n {
	case 0:
		return "hoje"
	case 1:
		return "há 1 dia"
	default:
		return fmt.Sprintf("há %d dias", n)
	}
}

var stateLabels = map[string]string{
	model.StateNew:          "Nova",
	model.StateSaved:        "Salva",
	model.StateDismissed:    "Descartada",
	model.StateApplied:      "Aplicada",
	model.StateScreening:    "Triagem",
	model.StateInterviewing: "Entrevistas",
	model.StateOffer:        "Oferta",
	model.StateAccepted:     "Aceita",
	model.StateRejected:     "Rejeitada",
	model.StateDeclined:     "Recusada por você",
	model.StateWithdrawn:    "Desistência",
}

func stateLabel(s string) string {
	if l, ok := stateLabels[s]; ok {
		return l
	}
	if s == "" {
		return "Sem candidatura"
	}
	return s
}

func seniorityLabel(s model.Seniority) string {
	switch s {
	case model.SeniorityIntern:
		return "estágio"
	case model.SeniorityJunior:
		return "júnior"
	case model.SeniorityMid:
		return "pleno"
	case model.SenioritySenior:
		return "sênior"
	case model.SeniorityStaff:
		return "staff"
	case "":
		return "—"
	}
	return string(s)
}

func componentLabel(name string) string {
	switch name {
	case score.ComponentSkills:
		return "Skills"
	case score.ComponentFamily:
		return "Família do cargo"
	case score.ComponentGoals:
		return "Metas"
	case score.ComponentSeniority:
		return "Senioridade"
	case score.ComponentCompensation:
		return "Remuneração"
	}
	return name
}

func (s *server) trackName(id string) string {
	if t, ok := s.d.Tracks[id]; ok && t.Name != "" {
		return t.Name
	}
	return id
}

// fmtDurDays renders a duration in days with one decimal: "2,5 dias".
func fmtDurDays(d time.Duration) string {
	days := d.Hours() / 24
	if math.Round(days*10) == 10 {
		return "1 dia"
	}
	return fmtDec(days, 1) + " dias"
}

// withGauges adds the instrument helpers (dials and tapes) to fm.
func withGauges(fm template.FuncMap) template.FuncMap {
	for k, v := range gaugeFuncs() {
		fm[k] = v
	}
	return fm
}
