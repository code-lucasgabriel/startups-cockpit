package web

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// maxAmount caps calculator inputs; anything above is a typo.
const maxAmount = 1e9

type calcForm struct {
	USDMonth, BRLMonth, CLTBRLMonth string
}

type calcResult struct {
	HasUSD     bool
	USDToBRL   float64
	HasBRL     bool
	BRLToUSD   float64
	HasCompare bool
	Compare    pipeline.Comparison
}

type closePage struct {
	base
	Bands         []pipeline.Band
	FX            float64
	Form          calcForm
	Calc          calcResult
	Errors        map[string]string
	Disclaimer    string
	Checklist     []pipeline.ChecklistItem
	ChecklistNote string
}

// thousandsRE matches numbers written with "." as thousands separator and no
// decimals, like "12.500" or "1.250.000".
var thousandsRE = regexp.MustCompile(`^\d{1,3}(\.\d{3})+$`)

// parseAmount reads a money amount typed in pt-BR or en-US style:
// "12.500,50", "12500.5", "12500", "12.500". Empty input is ok=true with 0.
func parseAmount(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "US$"), "R$")
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return 0, true
	}
	switch {
	case strings.Contains(s, ","):
		s = strings.ReplaceAll(s, ".", "")
		s = strings.Replace(s, ",", ".", 1)
	case thousandsRE.MatchString(s):
		s = strings.ReplaceAll(s, ".", "")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > maxAmount {
		return 0, false
	}
	return f, true
}

func (s *server) handleClose(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.d.Store.ListJobs(store.JobFilter{IncludeGone: true})
	if err != nil {
		s.serverError(w, err)
		return
	}
	q := r.URL.Query()
	p := closePage{
		base:          s.base("Fechar", "close"),
		Bands:         pipeline.Bands(jobs),
		FX:            s.d.Config.FX["BRL"],
		Form:          calcForm{USDMonth: q.Get("usd_month"), BRLMonth: q.Get("brl_month"), CLTBRLMonth: q.Get("clt_brl_month")},
		Errors:        map[string]string{},
		Disclaimer:    pipeline.CalculatorDisclaimer,
		Checklist:     pipeline.ContractChecklist(),
		ChecklistNote: pipeline.ContractChecklistNote,
	}
	usd, ok := parseAmount(p.Form.USDMonth)
	if !ok {
		p.Errors["usd_month"] = "Valor inválido."
	}
	brl, ok := parseAmount(p.Form.BRLMonth)
	if !ok {
		p.Errors["brl_month"] = "Valor inválido."
	}
	clt, ok := parseAmount(p.Form.CLTBRLMonth)
	if !ok {
		p.Errors["clt_brl_month"] = "Valor inválido."
	}
	if usd > 0 {
		p.Calc.HasUSD, p.Calc.USDToBRL = true, pipeline.USDMonthToBRLMonth(usd, s.d.Config)
	}
	if brl > 0 {
		p.Calc.HasBRL, p.Calc.BRLToUSD = true, pipeline.BRLMonthToUSDMonth(brl, s.d.Config)
	}
	if usd > 0 && clt > 0 {
		p.Calc.HasCompare, p.Calc.Compare = true, pipeline.CompareContractorCLT(usd, clt, s.d.Config)
	} else if clt > 0 && p.Errors["usd_month"] == "" {
		p.Errors["usd_month"] = "Para comparar com o CLT, informe também o valor contractor em USD/mês."
	}
	status := http.StatusOK
	if len(p.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	}
	s.render(w, status, "close", p)
}

// eligibilityWindow is the recent window of the health page's stats.
const eligibilityWindow = 30

type eligStats struct {
	Label            string
	Yes, No, Unknown int
	Total            int
	UnknownShare     float64
}

// sourceRow is a source's last runs plus whether config.yaml switched it off.
type sourceRow struct {
	store.SourceStatus
	Disabled bool
}

type healthPage struct {
	base
	Sources []sourceRow
	Never   []string // enabled sources without any finished run
	Stats   []eligStats
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	src, err := s.d.Store.SourceHealth()
	if err != nil {
		s.serverError(w, err)
		return
	}
	p := healthPage{base: s.base("Saúde das fontes", "health")}
	ran := map[string]bool{}
	for _, st := range src {
		ran[st.Source] = true
		p.Sources = append(p.Sources, sourceRow{SourceStatus: st, Disabled: s.sourceDisabled(st.Source)})
	}
	for _, cs := range s.d.Config.Sources {
		if cs.Enabled && !ran[cs.Name] {
			p.Never = append(p.Never, cs.Name)
		}
	}
	for _, win := range []struct {
		label string
		since time.Time
	}{
		{"Últimos 30 dias", s.now().AddDate(0, 0, -eligibilityWindow)},
		{"Desde o início", time.Time{}},
	} {
		yes, no, unk, err := s.d.Store.EligibilityStats(win.since)
		if err != nil {
			s.serverError(w, err)
			return
		}
		st := eligStats{Label: win.label, Yes: yes, No: no, Unknown: unk, Total: yes + no + unk}
		if st.Total > 0 {
			st.UnknownShare = float64(unk) / float64(st.Total)
		}
		p.Stats = append(p.Stats, st)
	}
	s.render(w, http.StatusOK, "health", p)
}

// sourceDisabled reports whether config.yaml lists the source with
// enabled: false. Its old runs stay visible but no longer count as broken.
// A source missing from the config is not considered disabled.
func (s *server) sourceDisabled(name string) bool {
	for _, cs := range s.d.Config.Sources {
		if cs.Name == name {
			return !cs.Enabled
		}
	}
	return false
}
