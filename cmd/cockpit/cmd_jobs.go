package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// shortDecision is the decision label that fits a table column.
func shortDecision(d string) string {
	switch d {
	case score.DecisionApplyNow:
		return "aplicar agora"
	case score.DecisionPrepareThenApply:
		return "preparar e aplicar"
	case score.DecisionApplyIfFast:
		return "aplicar se rápido"
	case score.DecisionIgnore:
		return "ignorar"
	}
	return d
}

func cmdFeed(c *cli, args []string) error {
	fs := c.newFlags("feed")
	minFit := fs.Int("min-fit", 0, "fit mínimo")
	family := fs.String("family", "", "família (platform, infra, backend, ...)")
	all := fs.Bool("all", false, "inclui vagas que falharam em filtros duros e descartadas")
	limit := fs.Int("limit", 50, "máximo de vagas (0 = todas)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("feed não recebe argumentos")
	}
	if *minFit < 0 || *minFit > 100 || *limit < 0 {
		return usagef("-min-fit vai de 0 a 100 e -limit não pode ser negativo")
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	items, err := a.Store.Feed(store.FeedFilter{
		IncludeFiltered: *all, IncludeDismissed: *all, MinFit: *minFit, Family: *family, Limit: *limit,
	})
	if err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Fprintln(c.stdout, "Feed vazio. Rode `cockpit collect` (e habilite fontes no config.yaml).")
		return nil
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	header := "FIT\tPRONTIDÃO\tDECISÃO\tEMPRESA\tCARGO\tELEGIBILIDADE\tID\tURL"
	if *all {
		header += "\tFILTRO"
	}
	fmt.Fprintln(tw, header)
	for _, it := range items {
		line := fmt.Sprintf("%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s", it.Score.Fit, it.Score.Readiness, shortDecision(it.Score.Decision),
			oneLine(it.Job.Company, 24), oneLine(it.Job.Title, 40), eligibilityShort(it.Job.BrazilEligible, it.Score.VerifyLocation),
			it.Job.ID, it.Job.URL)
		if *all {
			f := ""
			if !it.Score.Passed() {
				f = oneLine(strings.Join(it.Score.HardFilterFails, "; "), 60)
			} else if it.State == model.StateDismissed {
				f = "descartada"
			}
			line += "\t" + f
		}
		fmt.Fprintln(tw, line)
	}
	return tw.Flush()
}

func cmdJob(c *cli, args []string) error {
	pos, err := parse(c.newFlags("job"), args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("informe o id da vaga")
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	d, err := a.JobDetail(pos[0])
	if err != nil {
		return err
	}
	w := c.stdout
	printScore(w, a, d.Job, d.Score)
	j := d.Job
	fmt.Fprintln(w)
	facts := [][2]string{
		{"URL", j.URL}, {"Local", j.Location}, {"Família", j.Family}, {"Senioridade", string(j.Seniority)},
		{"Contrato", j.ContractType}, {"Moeda", j.Currency}, {"Fonte", j.Source},
	}
	if j.SalaryMinUSDYear > 0 || j.SalaryMaxUSDYear > 0 {
		facts = append(facts, [2]string{"Salário (USD/ano)", fmt.Sprintf("%d - %d", j.SalaryMinUSDYear, j.SalaryMaxUSDYear)})
	}
	if len(j.Tags) > 0 {
		facts = append(facts, [2]string{"Tags", strings.Join(j.Tags, ", ")})
	}
	if !j.FirstSeen.IsZero() {
		facts = append(facts, [2]string{"Vista em", j.FirstSeen.In(a.Location()).Format("2006-01-02")})
	}
	if !d.GoneAt.IsZero() {
		facts = append(facts, [2]string{"Sumiu em", d.GoneAt.In(a.Location()).Format("2006-01-02")})
	}
	for _, f := range facts {
		if f[1] != "" {
			fmt.Fprintf(w, "%s: %s\n", f[0], f[1])
		}
	}

	fmt.Fprintln(w, "\nProntidão por trilha (loop de entrevista):")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TRILHA\tPESO\tPROGRESSO\tCONTRIBUI")
	for _, l := range d.Loop {
		if l.Weight == 0 {
			continue
		}
		fmt.Fprintf(tw, "%s\t%.0f%%\t%.0f%%\t%.1f\n", l.Name, 100*l.Weight, 100*l.Progress, 100*l.Weight*l.Progress)
	}
	tw.Flush()
	if d.Score.BiggestGap != "" {
		for _, l := range d.Loop {
			if l.Track == d.Score.BiggestGap {
				fmt.Fprintf(w, "Para esta vaga, sua maior lacuna é %s (%.0f%%).\n", l.Name, 100*l.Progress)
			}
		}
	}

	if d.Application != nil {
		fmt.Fprintf(w, "\nPipeline: %s (atualizado em %s)\n", d.Application.State, d.Application.UpdatedAt.In(a.Location()).Format("2006-01-02"))
		for _, t := range d.Application.History {
			from := t.From
			if from == "" {
				from = "-"
			}
			note := ""
			if t.Note != "" {
				note = " · " + t.Note
			}
			fmt.Fprintf(w, "  %s  %s → %s%s\n", t.At.In(a.Location()).Format("2006-01-02"), from, t.To, note)
		}
		if len(d.Application.InterviewLog) > 0 {
			fmt.Fprintf(w, "  Entrevistas cobraram: %s\n", strings.Join(d.Application.InterviewLog, ", "))
		}
		if next := pipeline.NextStates(d.Application.State); len(next) > 0 {
			fmt.Fprintf(w, "  Próximos estados: %s\n", strings.Join(next, ", "))
		}
	} else {
		fmt.Fprintf(w, "\nPipeline: fora do pipeline (`cockpit app %s saved`)\n", j.ID)
	}
	fmt.Fprintf(w, "\nKit de aplicação (copie e cole):\n\n%s\n", strings.TrimRight(d.Kit, "\n"))
	return nil
}

func cmdApp(c *cli, args []string) error {
	fs := c.newFlags("app")
	note := fs.String("note", "", "nota da transição")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) >= 1 && pos[0] == "list" {
		for _, s := range pos[1:] {
			if !pipeline.IsKnown(s) {
				return usagef("estado desconhecido %q (estados: %s)", s, strings.Join(pipeline.States(), ", "))
			}
		}
		return appList(c, pos[1:])
	}
	if len(pos) != 2 {
		return usagef("informe o id da vaga e o novo estado, ou `list`")
	}
	if !pipeline.IsKnown(pos[1]) {
		return usagef("estado desconhecido %q (estados: %s)", pos[1], strings.Join(pipeline.States(), ", "))
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	ap, err := a.Transition(pos[0], pos[1], *note)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "%s agora está em %s.\n", ap.JobID, ap.State)
	if next := pipeline.NextStates(ap.State); len(next) > 0 {
		fmt.Fprintf(c.stdout, "Próximos estados: %s\n", strings.Join(next, ", "))
	}
	return nil
}

func appList(c *cli, states []string) error {
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	apps, err := a.Store.ListApplications(states...)
	if err != nil {
		return err
	}
	if len(apps) == 0 {
		fmt.Fprintln(c.stdout, "Nenhuma candidatura.")
		return nil
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ESTADO\tATUALIZADO\tEMPRESA\tCARGO\tFIT\tPRONTIDÃO\tID")
	for _, ap := range apps {
		company, title, fit, ready := "", "", "-", "-"
		if j, err := a.Store.GetJob(ap.JobID); err == nil {
			company, title = j.Company, j.Title
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if sc, _, err := a.Store.GetScore(ap.JobID); err == nil {
			fit, ready = strconv.Itoa(sc.Fit), strconv.Itoa(sc.Readiness)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", ap.State, ap.UpdatedAt.In(a.Location()).Format("2006-01-02"),
			oneLine(company, 24), oneLine(title, 40), fit, ready, ap.JobID)
	}
	return tw.Flush()
}

func cmdFollowUps(c *cli, args []string) error {
	if err := noArgs(c, "followups", args); err != nil {
		return err
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	fu, err := a.FollowUps()
	if err != nil {
		return err
	}
	if len(fu) == 0 {
		fmt.Fprintln(c.stdout, "Nenhum follow-up pendente.")
		return nil
	}
	for _, f := range fu {
		fmt.Fprintf(c.stdout, "- %s (%s)\n", f.Line(), f.JobID)
	}
	return nil
}

func cmdInterview(c *cli, args []string) error {
	pos, err := parse(c.newFlags("interview"), args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return usagef("informe o id da vaga e ao menos uma trilha (%s)", strings.Join(model.LoopTracks, ", "))
	}
	for _, t := range pos[1:] {
		if !containsStr(model.LoopTracks, t) {
			return usagef("trilha %q não faz parte do loop (%s)", t, strings.Join(model.LoopTracks, ", "))
		}
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	ap, err := a.RecordInterview(pos[0], pos[1:]...)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "Registrado. A empresa já cobrou: %s.\n", strings.Join(ap.InterviewLog, ", "))
	fmt.Fprintln(c.stdout, "A prontidão das vagas dessa empresa agora usa esses pesos.")
	return nil
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func cmdCover(c *cli, args []string) error {
	fs := c.newFlags("cover")
	tmpl := fs.String("template", "standard", "short | standard | impact")
	why := fs.String("why", "", "por que esta empresa (obrigatório)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("informe o id da vaga")
	}
	if strings.TrimSpace(*why) == "" {
		return usagef("informe -why \"por que esta empresa\"")
	}
	if _, ok := pipeline.DefaultCoverLetters[*tmpl]; !ok {
		return usagef("template desconhecido %q (short, standard, impact)", *tmpl)
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	letter, err := a.CoverLetter(pos[0], *tmpl, *why)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, letter)
	return nil
}

func cmdChecklist(c *cli, args []string) error {
	if err := noArgs(c, "checklist", args); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "Checklist de contrato")
	for i, it := range pipeline.ContractChecklist() {
		if it.Question == "" {
			fmt.Fprintf(c.stdout, "\n%s\n", it.Title)
			continue
		}
		fmt.Fprintf(c.stdout, "\n%d. %s\n   %s\n", i+1, it.Title, it.Question)
	}
	return nil
}
