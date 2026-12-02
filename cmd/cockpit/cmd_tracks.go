package main

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

func cmdLog(c *cli, args []string) error {
	fs := c.newFlags("log")
	minutes := fs.Int("minutes", 0, "minutos gastos")
	selfScore := fs.Int("score", 0, "nota da rubrica, 1-5")
	link := fs.String("link", "", "link da evidência (gravação, PR, doc)")
	note := fs.String("note", "", "nota livre")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usagef("informe a trilha e o item")
	}
	if *minutes < 0 || *selfScore < 0 || *selfScore > 5 {
		return usagef("-minutes não pode ser negativo e -score vai de 1 a 5")
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	t, ok := a.Tracks[pos[0]]
	if !ok {
		return usagef("trilha desconhecida %q (trilhas: %s)", pos[0], strings.Join(tracks.IDs(a.Tracks), ", "))
	}
	if _, ok := t.Item(pos[1]); !ok {
		return usagef("item %q não existe na trilha %s (veja `cockpit today`)", pos[1], t.ID)
	}
	res, err := a.LogEvidence(model.Evidence{
		TrackID: pos[0], ItemID: pos[1], Minutes: *minutes, SelfScore: *selfScore, Link: *link, Note: *note,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "Registrado: %s / %s.\n", res.Track.Name, res.Item.Title)
	if res.Counts {
		fmt.Fprintln(c.stdout, "Conta para o progresso.")
	} else {
		fmt.Fprintf(c.stdout, "Não conta para o progresso. Regra da trilha: %s\n", strings.TrimSpace(res.Track.Evidence))
	}
	if !res.NextReview.IsZero() {
		fmt.Fprintf(c.stdout, "Próxima revisão: %s.\n", res.NextReview.In(a.Location()).Format("2006-01-02"))
	}
	return nil
}

// bar draws a 20-cell progress bar.
func bar(p float64) string {
	n := int(p*20 + 0.5)
	n = min(20, max(0, n))
	return "[" + strings.Repeat("#", n) + strings.Repeat(".", 20-n) + "]"
}

func cmdTracks(c *cli, args []string) error {
	if err := noArgs(c, "tracks", args); err != nil {
		return err
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	st, err := a.TrackStatuses()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TRILHA\tPROGRESSO\t\tFEITOS\tREVISÕES\tID")
	due := 0
	for _, s := range st {
		due += len(s.Due)
		fmt.Fprintf(tw, "%s\t%s\t%3.0f%%\t%d/%d\t%d\t%s\n", s.Track.Name, bar(s.Progress), 100*s.Progress, s.Done, len(s.Track.Items), len(s.Due), s.Track.ID)
	}
	tw.Flush()
	streak, err := a.Streak()
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "\nSequência: %d dia(s). Revisões pendentes: %d.\n", streak, due)
	return nil
}

func cmdToday(c *cli, args []string) error {
	if err := noArgs(c, "today", args); err != nil {
		return err
	}
	a, err := c.openApp(false)
	if err != nil {
		return err
	}
	defer a.Close()
	s, err := a.Today()
	if err != nil {
		return err
	}
	w := c.stdout
	fmt.Fprintln(w, "Sessão de hoje")
	if p := s.NewProblem; p != nil {
		fmt.Fprintf(w, "\n1. Problema novo: %s", p.Title)
		if p.Difficulty != "" {
			fmt.Fprintf(w, " (%s, até %d min)", p.Difficulty, tracks.TargetMinutes(p.Difficulty))
		}
		fmt.Fprintln(w)
		if p.URL != "" {
			fmt.Fprintf(w, "   %s\n", p.URL)
		}
		fmt.Fprintf(w, "   cockpit log %s %s -minutes N\n", model.TrackLiveCoding, p.ID)
	} else {
		fmt.Fprintln(w, "\n1. Todos os problemas resolvidos. Foque nas revisões.")
	}
	if len(s.Reviews) == 0 {
		fmt.Fprintln(w, "\n2. Nenhuma revisão pendente.")
	} else {
		fmt.Fprintf(w, "\n2. Revisões pendentes (%d):\n", len(s.Reviews))
		for _, r := range s.Reviews {
			fmt.Fprintf(w, "   - %s: %s (desde %s)  cockpit log %s %s\n", a.TrackName(r.TrackID), r.Item.Title,
				r.Due.In(a.Location()).Format("2006-01-02"), r.TrackID, r.Item.ID)
		}
	}
	if e := s.English; e != nil {
		fmt.Fprintf(w, "\n3. Inglês, %d min gravados: %s\n   cockpit log %s %s -minutes %d -score N\n", s.EnglishMinutes, e.Title, model.TrackEnglish, e.ID, s.EnglishMinutes)
	}
	return nil
}

func cmdGaps(c *cli, args []string) error {
	if err := noArgs(c, "gaps", args); err != nil {
		return err
	}
	a, err := c.openApp(true)
	if err != nil {
		return err
	}
	defer a.Close()
	g, err := a.Gaps()
	if err != nil {
		return err
	}
	w := c.stdout
	if g.Jobs == 0 {
		fmt.Fprintln(w, "Sem vagas para analisar. Salve vagas com `cockpit app <id> saved` ou rode `cockpit collect`.")
		return nil
	}
	basis := "vagas salvas ou em processo"
	if g.Basis == "feed" {
		basis = "vagas do feed (nenhuma salva ainda)"
	}
	fmt.Fprintf(w, "Lacunas em %d %s\n\nSkills mais pedidas:\n", g.Jobs, basis)
	for i, s := range g.Skills {
		if i == 15 {
			fmt.Fprintf(w, "  ... e mais %d skills\n", len(g.Skills)-i)
			break
		}
		mark := ""
		if s.Level <= 1 {
			mark = "  <- lacuna"
		}
		fmt.Fprintf(w, "  %s aparece em %.0f%% (%d/%d) e você está em nível %d%s\n", s.Skill, 100*s.Share, s.Jobs, g.Jobs, s.Level, mark)
	}
	fmt.Fprintln(w, "\nTrilhas que mais seguram a prontidão:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  TRILHA\tPESO MÉDIO\tPROGRESSO\tPONTOS PERDIDOS\tMAIOR LACUNA EM")
	for _, t := range g.Tracks {
		fmt.Fprintf(tw, "  %s\t%.0f%%\t%.0f%%\t%.1f\t%d vaga(s)\n", t.Name, 100*t.Weight, 100*t.Progress, 100*t.Gap, t.Biggest)
	}
	return tw.Flush()
}
