package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/app"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/web"
)

func cmdBands(c *cli, args []string) error {
	fs := c.newFlags("bands")
	family := fs.String("family", "", "só esta família")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("bands não recebe argumentos")
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	bands, err := a.Bands(*family)
	if err != nil {
		return err
	}
	if len(bands) == 0 {
		fmt.Fprintln(c.stdout, "Nenhuma vaga com salário informado ainda.")
		return nil
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "FAMÍLIA\tSENIORIDADE\tELEGÍVEL BR\tN\tP25\tP50\tP75\t")
	for _, b := range bands {
		fam, sen := b.Family, string(b.Seniority)
		if fam == "" {
			fam = "-"
		}
		if sen == "" {
			sen = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t\n", fam, sen, b.BrazilEligible, b.N, money(b.P25), money(b.P50), money(b.P75))
	}
	tw.Flush()
	fmt.Fprintln(c.stdout, "\nValores em USD/ano, das vagas coletadas que informam salário.")
	return nil
}

// money formats an amount with thousands separators and no decimals.
func money(v float64) string {
	n := int64(v + 0.5)
	if v < 0 {
		n = int64(v - 0.5)
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var out []byte
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, '.')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// fxConfig loads the config with the day's fixed exchange rates when the
// database exists, else the config's own rates.
func (c *cli) fxConfig() (profile.Config, error) {
	a, err := c.openApp(false)
	if err != nil {
		return profile.Config{}, err
	}
	defer a.Close()
	return a.EffectiveConfig(), nil
}

func cmdCalc(c *cli, args []string) error {
	fs := c.newFlags("calc")
	usd := fs.Float64("usd", 0, "valor mensal em USD")
	brl := fs.Float64("brl", 0, "valor mensal em BRL")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 || (*usd > 0) == (*brl > 0) || *usd < 0 || *brl < 0 {
		return usagef("informe só um entre -usd N e -brl N (valores mensais positivos)")
	}
	cfg, err := c.fxConfig()
	if err != nil {
		return err
	}
	rate := cfg.FX["BRL"]
	if rate <= 0 {
		return errors.New("config.yaml sem taxa fx.BRL")
	}
	usdMonth, brlMonth := *usd, *brl
	if usdMonth > 0 {
		brlMonth = pipeline.USDMonthToBRLMonth(usdMonth, cfg)
	} else {
		usdMonth = pipeline.BRLMonthToUSDMonth(brlMonth, cfg)
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "\tMÊS\tANO (×12)\t")
	fmt.Fprintf(tw, "USD\t%s\t%s\t\n", money(usdMonth), money(pipeline.MonthToYear(usdMonth)))
	fmt.Fprintf(tw, "BRL\t%s\t%s\t\n", money(brlMonth), money(pipeline.MonthToYear(brlMonth)))
	tw.Flush()
	fmt.Fprintf(c.stdout, "\nCâmbio: 1 USD = %.2f BRL.\n%s\n", rate, pipeline.CalculatorDisclaimer)
	return nil
}

func cmdCompare(c *cli, args []string) error {
	fs := c.newFlags("compare")
	usd := fs.Float64("usd-month", 0, "oferta contractor, USD por mês")
	clt := fs.Float64("clt-month", 0, "oferta CLT, BRL por mês (bruto)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 || *usd <= 0 || *clt <= 0 {
		return usagef("informe -usd-month N e -clt-month N (positivos)")
	}
	cfg, err := c.fxConfig()
	if err != nil {
		return err
	}
	cmp := pipeline.CompareContractorCLT(*usd, *clt, cfg)
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "\tBRL/MÊS\tBRL/ANO\tUSD/ANO\t")
	fmt.Fprintf(tw, "Contractor\t%s\t%s\t%s\t\n", money(cmp.ContractorBRLMonth), money(cmp.ContractorBRLYear), money(cmp.ContractorUSDYear))
	fmt.Fprintf(tw, "CLT (13º + 1/3 férias)\t%s\t%s\t%s\t\n", money(cmp.CLTBRLMonthEquivalent), money(cmp.CLTBRLYear), money(cmp.CLTUSDYear))
	tw.Flush()
	diff := "contractor paga mais"
	if cmp.DiffBRLYear < 0 {
		diff = "CLT paga mais"
	}
	fmt.Fprintf(c.stdout, "\nDiferença bruta por ano: %s BRL (%s).\n", money(cmp.DiffBRLYear), diff)
	fmt.Fprintf(c.stdout, "Câmbio: 1 USD = %.2f BRL. CLT mensal equivalente = anual / 12.\n", cmp.FXBRLPerUSD)
	for _, n := range cmp.Notes {
		fmt.Fprintf(c.stdout, "- %s\n", n)
	}
	fmt.Fprintln(c.stdout, cmp.Disclaimer)
	return nil
}

func cmdMetrics(c *cli, args []string) error {
	if err := noArgs(c, "metrics", args); err != nil {
		return err
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	m, err := a.Metrics()
	if err != nil {
		return err
	}
	w := c.stdout
	f := m.Funnel
	fmt.Fprintln(w, "Pipeline")
	fmt.Fprintf(w, "  candidaturas: %d · salvas %d · aplicadas %d · screening %d · entrevistas %d · ofertas %d · aceitas %d\n",
		f.Total, f.Saved, f.Applied, f.Screening, f.Interviewing, f.Offer, f.Accepted)
	fmt.Fprintf(w, "  rejeitadas %d · desistências %d · recusadas %d · descartadas %d\n", f.Rejected, f.Withdrawn, f.Declined, f.Dismissed)
	fmt.Fprintf(w, "  taxa de resposta: %.0f%%\n", 100*f.ResponseRate)
	for _, sc := range f.Conversion {
		fmt.Fprintf(w, "  %s → %s: %.0f%%\n", sc.From, sc.To, 100*sc.Rate)
	}
	if m.MedianTimeToApply > 0 {
		fmt.Fprintf(w, "  tempo mediano até aplicar: %s\n", days(m.MedianTimeToApply))
	} else {
		fmt.Fprintln(w, "  tempo mediano até aplicar: sem dados")
	}
	if m.AppliedScored > 0 {
		fmt.Fprintf(w, "  prontidão média das vagas aplicadas: %.0f (%d vagas)\n", m.AvgReadinessApplied, m.AppliedScored)
	} else {
		fmt.Fprintln(w, "  prontidão média das vagas aplicadas: sem dados")
	}
	total := m.EligibleYes + m.EligibleNo + m.EligibleUnknown
	fmt.Fprintln(w, "\nSistema")
	fmt.Fprintf(w, "  vagas coletadas: %d · elegíveis %d · não elegíveis %d · desconhecidas %d (%.0f%%)\n",
		total, m.EligibleYes, m.EligibleNo, m.EligibleUnknown, 100*m.UnknownShare)
	fmt.Fprintf(w, "  vagas novas elegíveis nos últimos 7 dias: %d\n", m.NewEligibleWeek)
	fmt.Fprintf(w, "  empresas monitoradas: %d (%d com ATS detectado)\n", m.Companies, m.CompaniesWithATS)
	fmt.Fprintf(w, "  fontes saudáveis: %d de %d habilitadas\n", m.SourcesHealthy, m.SourcesTotal)
	return nil
}

func days(d time.Duration) string {
	return fmt.Sprintf("%.1f dias", d.Hours()/24)
}

func cmdServe(c *cli, args []string) error {
	fs := c.newFlags("serve")
	addr := fs.String("addr", "127.0.0.1:8080", "endereço (só localhost por padrão)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("serve não recebe argumentos")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return usagef("endereço inválido %q: %v", *addr, err)
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	deps := web.Deps{Store: a.Store, Profile: a.Profile, Config: a.EffectiveConfig(), Tracks: a.Tracks, Now: c.now,
		ProfilePath: c.profilePath}
	if a.StatePath != "" {
		deps.DataDir = filepath.Dir(a.StatePath)
	}
	var rescoreMu sync.Mutex
	deps.OnProfileSaved = func(p *profile.Profile) error {
		rescoreMu.Lock()
		defer rescoreMu.Unlock()
		a.Profile = p
		_, err := a.Rescore()
		return err
	}
	deps.CheckStartup = func(ctx context.Context, id string) error {
		_, err := a.CheckStartup(ctx, id)
		return err
	}
	// Fetching never reads the profile, so it runs without the lock and a
	// profile saved meanwhile is not held up for minutes; only the rescore
	// takes it.
	fetchAndRescore := func(ctx context.Context, sources ...string) error {
		_, ferr := a.Fetch(ctx, sources...)
		rescoreMu.Lock()
		defer rescoreMu.Unlock()
		_, rerr := a.Rescore()
		return errors.Join(ferr, rerr)
	}
	deps.Collect = func(ctx context.Context) error { return fetchAndRescore(ctx) }
	deps.SyncPractice = func(ctx context.Context) error { return fetchAndRescore(ctx, app.PracticeSource) }
	deps.PracticeDue = a.PracticeDue
	if dir, err := filepath.Abs("."); err == nil {
		deps.SearchPrompt = func() string {
			rescoreMu.Lock()
			defer rescoreMu.Unlock()
			return a.SearchPrompt(dir)
		}
	}
	deps.Background = c.ctx
	loopback := isLoopback(host)
	if loopback {
		// Only answer to loopback names, so a DNS-rebinding page can't reach the UI.
		deps.AllowedHosts = []string{"localhost", "127.0.0.1", "::1"}
	}
	h, err := web.New(deps)
	if err != nil {
		return err
	}
	if !loopback {
		fmt.Fprintf(c.stderr, "aviso: %s não é localhost; seus dados ficam expostos na rede.\n", *addr)
	}
	fmt.Fprintf(c.stdout, "Cockpit em http://%s (Ctrl+C para parar)\n", *addr)
	if a.Profile.NeedsOnboarding() {
		fmt.Fprintf(c.stdout, "Perfil ainda não preenchido: abra http://%s/setup para enviar seu CV e seus objetivos.\n", *addr)
	}
	listen := c.listen
	if listen == nil {
		listen = func(addr string, h http.Handler) error { return serveHTTP(c.ctx, addr, h) }
	}
	return listen(*addr, h)
}

// serveHTTP serves h until ctx is cancelled, then shuts down gracefully.
func serveHTTP(ctx context.Context, addr string, h http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
}

// isLoopback reports whether host (from -addr) only listens on this machine.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
