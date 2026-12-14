package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/app"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

func noArgs(c *cli, name string, args []string) error {
	pos, err := parse(c.newFlags(name), args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("%s não recebe argumentos", name)
	}
	return nil
}

func cmdCollect(c *cli, args []string) error {
	pos, err := parse(c.newFlags("collect"), args)
	if err != nil {
		return err
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	if len(pos) == 0 && !anyEnabled(a) {
		fmt.Fprintln(c.stdout, "Nenhuma fonte habilitada em config.yaml (enabled: true) e nenhuma citada.")
		return nil
	}
	rep, err := a.Collect(c.ctx, pos...)
	var unk *app.UnknownSourceError
	if errors.As(err, &unk) {
		return usagef("%v", err)
	}
	printCollect(c.stdout, rep)
	return err
}

func anyEnabled(a *app.App) bool {
	for _, s := range a.Config.Sources {
		if s.Enabled {
			return true
		}
	}
	return false
}

func printCollect(w io.Writer, rep app.CollectReport) {
	if len(rep.Sources) == 0 {
		fmt.Fprintln(w, "Nenhuma fonte coletada.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "FONTE\tENCONTRADAS\tNOVAS\tATUALIZADAS\tDUPLICADAS\tSUMIRAM\tEMPRESAS\tATS DETECTADO\tERRO")
	for _, s := range rep.Sources {
		errText := ""
		if s.Err != nil {
			errText = oneLine(s.Err.Error(), 100)
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\n",
			s.Source, s.Found, s.New, s.Updated, s.Duplicates, s.Gone, s.Companies, s.Detected, errText)
	}
	tw.Flush()
	fmt.Fprintf(w, "\n%d vagas novas, %d vagas com score recalculado.\n", rep.NewJobs(), rep.Rescored)
	if n := rep.NewSolves(); n > 0 {
		fmt.Fprintf(w, "%d problema(s) resolvido(s) importado(s) das contas de prática.\n", n)
	}
	if n := rep.NewStartups(); n > 0 {
		fmt.Fprintf(w, "%d startups novas com rodada recente: veja a página Startups.\n", n)
	}
	if f := rep.Failed(); len(f) > 0 {
		fmt.Fprintf(w, "%d fonte(s) com erro: veja `cockpit health`.\n", len(f))
	}
}

func cmdDiscover(c *cli, args []string) error {
	if err := noArgs(c, "discover", args); err != nil {
		return err
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	rep, err := a.Discover(c.ctx)
	printCollect(c.stdout, rep)
	if err != nil {
		return err
	}
	total, err := a.Store.CountCompanies(store.AnyATS)
	if err != nil {
		return err
	}
	withATS, err := a.Store.CountCompanies(store.WithATS)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "Empresas no registro: %d (%d com ATS detectado, monitoradas pelos coletores greenhouse/lever/ashby quando habilitados).\n", total, withATS)
	return nil
}

func cmdRescore(c *cli, args []string) error {
	if err := noArgs(c, "rescore", args); err != nil {
		return err
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	n, err := a.Rescore()
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "%d vagas com score recalculado.\n", n)
	return nil
}

func cmdRenormalize(c *cli, args []string) error {
	if err := noArgs(c, "renormalize", args); err != nil {
		return err
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	n, scored, err := a.Renormalize()
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "%d vagas renormalizadas; %d com score recalculado.\n", n, scored)
	return nil
}

func cmdRun(c *cli, args []string) error {
	if err := noArgs(c, "run", args); err != nil {
		return err
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	a.Notifier = c.notifiers(a)
	a.Sleep = c.sleep
	if a.Notifier == nil {
		fmt.Fprintln(c.stdout, "Nenhum canal de notificação configurado: o resumo não será enviado.")
	} else {
		fmt.Fprintf(c.stdout, "Resumo diário via %s.\n", a.Notifier.Name())
	}
	a.OnCycle = func(r app.CycleReport) {
		ts := r.At.Format("2006-01-02 15:04")
		if r.Collect != nil {
			fmt.Fprintf(c.stdout, "%s coletado: %s (%d novas)\n", ts, strings.Join(r.Due, ", "), r.Collect.NewJobs())
			for _, s := range r.Collect.Failed() {
				fmt.Fprintf(c.stdout, "%s   %s: %s\n", ts, s.Source, oneLine(s.Err.Error(), 200))
			}
		}
		if r.CollectErr != nil {
			fmt.Fprintf(c.stderr, "%s erro na coleta: %v\n", ts, r.CollectErr)
		}
		if r.DigestSent {
			fmt.Fprintf(c.stdout, "%s resumo enviado (%d vagas)\n", ts, r.Digest.TotalJobs)
		}
		if r.DigestErr != nil {
			fmt.Fprintf(c.stderr, "%s erro no resumo: %v\n", ts, r.DigestErr)
		}
	}
	fmt.Fprintln(c.stdout, "Agendador rodando. Ctrl+C para parar.")
	if err := a.Run(c.ctx); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "Agendador parado.")
	return nil
}

func cmdDigest(c *cli, args []string) error {
	fs := c.newFlags("digest")
	since := fs.Duration("since", 0, "janela (ex.: 24h); padrão: desde o último resumo enviado")
	send := fs.Bool("send", false, "envia pelos canais configurados (Telegram, e-mail)")
	asHTML := fs.Bool("html", false, "imprime a versão HTML")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("digest não recebe argumentos")
	}
	if *since < 0 {
		return usagef("-since deve ser positivo")
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	var from time.Time
	if *since > 0 {
		from = c.now().Add(-*since)
	}
	if *send {
		n := c.notifiers(a)
		if n == nil {
			return errors.New("nenhum canal configurado: preencha notify.telegram no config.yaml ou notify.email + COCKPIT_SMTP_*")
		}
		d, sent, err := a.SendDigest(c.ctx, n, from)
		if err != nil {
			return err
		}
		if !sent {
			fmt.Fprintln(c.stdout, "Nada novo: resumo não enviado.")
			return nil
		}
		fmt.Fprintf(c.stdout, "Resumo enviado via %s (%d vagas).\n", n.Name(), d.TotalJobs)
		return nil
	}
	d, err := a.Digest(from)
	if err != nil {
		return err
	}
	if *asHTML {
		fmt.Fprint(c.stdout, d.HTML())
		return nil
	}
	fmt.Fprint(c.stdout, d.Text())
	return nil
}

func cmdHealth(c *cli, args []string) error {
	if err := noArgs(c, "health", args); err != nil {
		return err
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	health, err := a.Store.SourceHealth()
	if err != nil {
		return err
	}
	byName := map[string]store.SourceStatus{}
	for _, h := range health {
		byName[h.Source] = h
	}
	enabled := map[string]bool{}
	var names []string
	for _, s := range a.Config.Sources {
		if !enabled[s.Name] {
			names = append(names, s.Name)
		}
		enabled[s.Name] = enabled[s.Name] || s.Enabled
	}
	for _, h := range health {
		if _, ok := enabled[h.Source]; !ok {
			names = append(names, h.Source)
		}
	}
	if len(names) == 0 {
		fmt.Fprintln(c.stdout, "Nenhuma fonte configurada nem coletada.")
		return nil
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "FONTE\tHABILITADA\tÚLTIMA COLETA\tVAGAS\tZERO SEGUIDAS\tCOLETAS\tSTATUS\tERRO")
	healthy, total := 0, 0
	for _, n := range names {
		on := "não"
		if enabled[n] {
			on = "sim"
			total++
		}
		h, ran := byName[n]
		if !ran {
			fmt.Fprintf(tw, "%s\t%s\t-\t-\t-\t0\tnunca rodou\t\n", n, on)
			continue
		}
		status := "ok"
		switch {
		case h.LastError != "":
			status = "erro"
		case h.ConsecutiveZero > 0:
			status = "alerta: 0 vagas"
		}
		if h.Healthy && enabled[n] {
			healthy++
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\n", n, on, h.LastFinished.In(a.Location()).Format("2006-01-02 15:04"),
			h.LastFound, h.ConsecutiveZero, h.Runs, status, oneLine(h.LastError, 80))
	}
	tw.Flush()
	fmt.Fprintf(c.stdout, "\nFontes saudáveis: %d de %d habilitadas.\n", healthy, total)
	return nil
}

func cmdCompany(c *cli, args []string) error {
	fs := c.newFlags("company")
	domain := fs.String("domain", "", "site da empresa, ex.: acme.com")
	slug := fs.String("slug", "", "slug do quadro de vagas, se souber (ex.: acme em boards.greenhouse.io/acme)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("informe o nome da empresa (entre aspas se tiver espaço)")
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	res, err := a.AddCompany(c.ctx, pos[0], *domain, *slug)
	if err != nil {
		return err
	}
	co := res.Company
	switch {
	case res.Already:
		fmt.Fprintf(c.stdout, "%s já está no cockpit (%s/%s).\n", co.Name, co.ATS, co.ATSSlug)
	case res.Detected:
		fmt.Fprintf(c.stdout, "Adicionada: %s (%s/%s). As vagas entram na próxima coleta de %s.\n", co.Name, co.ATS, co.ATSSlug, co.ATS)
	default:
		fmt.Fprintf(c.stdout, "Adicionada sem quadro de vagas: %s. Não achei Greenhouse, Lever nem Ashby; passe -slug ou -domain se souber.\n", co.Name)
	}
	return nil
}
