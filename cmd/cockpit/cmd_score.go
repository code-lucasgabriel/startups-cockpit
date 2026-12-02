package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/code-lucasgabriel/startups-cockpit/app"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/score"
)

// examples are copies of config/*.example.yaml (a test keeps them equal):
// the embed directive cannot reach outside the package directory.
//
//go:embed examples/config.example.yaml examples/profile.example.yaml
var examples embed.FS

func cmdInit(c *cli, args []string) error {
	fs := c.newFlags("init")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("init não recebe argumentos")
	}
	for _, f := range []struct{ src, dst string }{
		{"examples/config.example.yaml", c.configPath},
		{"examples/profile.example.yaml", c.profilePath},
	} {
		if _, err := os.Stat(f.dst); err == nil {
			fmt.Fprintf(c.stdout, "%s já existe, mantido\n", f.dst)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		b, err := examples.ReadFile(f.src)
		if err != nil {
			return err
		}
		if dir := filepath.Dir(f.dst); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if err := os.WriteFile(f.dst, b, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "criado %s\n", f.dst)
	}
	fmt.Fprintln(c.stdout, "\nPróximos passos: preencha o profile.yaml, habilite fontes no config.yaml e rode `cockpit collect`.")
	return nil
}

// scoreApp builds an App for scoring a file: the database is used (for
// track progress) only when it already exists, so `score` works anywhere.
func (c *cli) scoreApp() (*app.App, error) {
	cfg, err := profile.LoadConfig(c.configPath)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(app.ResolveDBPath(c.configPath, cfg.DBPath)); err == nil {
		return c.openApp(true)
	}
	p, err := profile.LoadProfile(c.profilePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w (rode `cockpit init` e preencha o profile.yaml)", err)
		}
		return nil, err
	}
	a, err := app.New(nil, p, cfg)
	if err != nil {
		return nil, err
	}
	c.setup(a)
	return a, nil
}

func cmdScore(c *cli, args []string) error {
	fs := c.newFlags("score")
	asJSON := fs.Bool("json", false, "imprime o model.Score em JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("informe um arquivo JSON de vaga")
	}
	a, err := c.scoreApp()
	if err != nil {
		return err
	}
	defer a.Close()
	j, sc, err := a.ScoreFile(pos[0])
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(sc)
	}
	printScore(c.stdout, a, j, sc)
	return nil
}

// printScore prints the score with its breakdown table.
func printScore(w io.Writer, a *app.App, j model.Job, sc model.Score) {
	title := j.Title
	if j.Company != "" {
		title += ", " + j.Company
	}
	fmt.Fprintf(w, "%s (%s)\n", title, j.ID)
	fmt.Fprintf(w, "Fit: %d/100   Prontidão: %d/100\n", sc.Fit, sc.Readiness)
	fmt.Fprintf(w, "Decisão: %s\n", score.DecisionLabel(sc.Decision))
	if sc.BiggestGap != "" {
		fmt.Fprintf(w, "Maior lacuna: %s (estude antes da entrevista)\n", a.TrackName(sc.BiggestGap))
	}
	fmt.Fprintf(w, "Elegibilidade: %s\n", eligibilityText(j, sc))
	if sc.Passed() {
		fmt.Fprintln(w, "Filtros duros: ok")
	} else {
		fmt.Fprintf(w, "Filtros duros: falhou (%s)\n", strings.Join(sc.HardFilterFails, "; "))
	}
	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "COMPONENTE\tVALOR\tPESO\tPONDERADO\tDETALHE")
	total := 0.0
	for _, comp := range sc.Breakdown.Components {
		fmt.Fprintf(tw, "%s\t%.2f\t%.2f\t%.3f\t%s\n", componentName(comp.Name), comp.Value, comp.Weight, comp.Weighted, comp.Detail)
		total += comp.Weighted
	}
	fmt.Fprintf(tw, "Fit\t\t\t%.3f\t= %d\n", total, sc.Fit)
	tw.Flush()
	if sc.Breakdown.Summary != "" {
		fmt.Fprintf(w, "\n%s\n", sc.Breakdown.Summary)
	}
}

func componentName(n string) string {
	switch n {
	case score.ComponentSkills:
		return "Skills"
	case score.ComponentFamily:
		return "Família"
	case score.ComponentGoals:
		return "Metas"
	case score.ComponentSeniority:
		return "Senioridade"
	case score.ComponentCompensation:
		return "Remuneração"
	}
	return n
}

// eligibilityText is the eligibility with its evidence and badge.
func eligibilityText(j model.Job, sc model.Score) string {
	s := eligibilityShort(j.BrazilEligible, sc.VerifyLocation)
	if j.EligibilityEvidence != "" {
		s += fmt.Sprintf(" (%s)", oneLine(j.EligibilityEvidence, 80))
	}
	return s
}

func eligibilityShort(e model.Eligibility, verify bool) string {
	switch {
	case e == model.EligibleYes:
		return "sim"
	case e == model.EligibleNo:
		return "não"
	case verify || e == model.EligibleUnknown || e == "":
		return "verificar local"
	}
	return string(e)
}
