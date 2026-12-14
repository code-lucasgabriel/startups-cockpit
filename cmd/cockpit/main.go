// Command cockpit is the CLI for the startup jobs cockpit: it collects jobs,
// scores them against profile.yaml, tracks preparation and the application
// pipeline, and serves the local web UI.
//
// Usage:
//
//	cockpit [-config config.yaml] [-profile profile.yaml] <command> [args]
//
// Run `cockpit help` for the list of commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/app"
	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/notify"
)

// Exit codes.
const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process: it parses args, runs one command and
// returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	return newCLI(stdout, stderr).run(args)
}

// cli holds the global flags and the hooks tests replace.
type cli struct {
	stdout, stderr io.Writer
	configPath     string
	profilePath    string

	now      func() time.Time
	getenv   func(string) string
	ctx      context.Context
	client   *collectors.Client                               // nil: built from the config
	notifier notify.Notifier                                  // nil: built from the config
	listen   func(addr string, h http.Handler) error          // nil: a real HTTP server
	sleep    func(ctx context.Context, d time.Duration) error // scheduler sleep; nil: real
}

func newCLI(stdout, stderr io.Writer) *cli {
	return &cli{stdout: stdout, stderr: stderr, now: time.Now, getenv: os.Getenv}
}

// usageError makes run exit with code 2.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return &usageError{fmt.Sprintf(format, a...)} }

type command struct {
	name    string
	args    string // usage after the name
	summary string
	run     func(c *cli, args []string) error
}

var commands []command

func init() {
	commands = []command{
		{"init", "", "cria config.yaml e profile.yaml a partir dos exemplos", cmdInit},
		{"score", "[-json] <job.json>", "calcula fit, prontidão e decisão de uma vaga em JSON", cmdScore},
		{"collect", "[fontes...]", "coleta as fontes habilitadas (ou as citadas) e recalcula scores", cmdCollect},
		{"discover", "", "descobre empresas (YC, a16z) e detecta o ATS delas", cmdDiscover},
		{"company", "<nome> [-domain D] [-slug S]", "adiciona uma empresa e acha o quadro de vagas dela (Greenhouse, Lever, Ashby)", cmdCompany},
		{"rescore", "", "recalcula o score de todas as vagas abertas", cmdRescore},
		{"renormalize", "", "reaplica as regras às vagas salvas (elegibilidade, salário, família) e recalcula scores", cmdRenormalize},
		{"run", "", "agendador: coleta cada fonte no seu intervalo e envia o resumo diário", cmdRun},
		{"digest", "[-since 24h] [-send] [-html]", "resumo das vagas novas elegíveis", cmdDigest},
		{"feed", "[-min-fit N] [-family X] [-all] [-limit N]", "vagas ordenadas por fit", cmdFeed},
		{"job", "<id>", "detalhe da vaga: score, prontidão por trilha, kit de aplicação", cmdJob},
		{"app", "<job-id> <estado> [-note ...] | list [estados...]", "move a vaga no pipeline ou lista candidaturas", cmdApp},
		{"followups", "", "candidaturas sem resposta há mais de 7 dias", cmdFollowUps},
		{"interview", "<job-id> <trilha>...", "registra o que foi cobrado numa entrevista", cmdInterview},
		{"log", "<trilha> <item> [-minutes N] [-score N] [-link URL] [-note ...]", "registra uma evidência de prática", cmdLog},
		{"tracks", "", "progresso das trilhas, sequência e revisões pendentes", cmdTracks},
		{"today", "", "sessão de prática do dia", cmdToday},
		{"gaps", "", "lacunas mais citadas nas vagas salvas", cmdGaps},
		{"bands", "[-family X]", "faixas salariais coletadas (p25/p50/p75)", cmdBands},
		{"calc", "-usd N | -brl N", "converte salário mensal USD ↔ BRL", cmdCalc},
		{"compare", "-usd-month N -clt-month N", "compara oferta contractor (USD) com CLT (BRL)", cmdCompare},
		{"checklist", "", "checklist de contrato antes de assinar", cmdChecklist},
		{"cover", "<job-id> [-template short|standard|impact] [-why \"...\"]", "cover letter a partir de template", cmdCover},
		{"health", "", "saúde das fontes de coleta", cmdHealth},
		{"metrics", "", "funil, taxa de resposta, elegibilidade e outras métricas", cmdMetrics},
		{"serve", "[-addr 127.0.0.1:8080]", "interface web local", cmdServe},
		{"help", "", "mostra esta ajuda", cmdHelp},
	}
}

func findCommand(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

func (c *cli) run(args []string) int {
	fs := flag.NewFlagSet("cockpit", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	fs.StringVar(&c.configPath, "config", "config.yaml", "caminho do config.yaml")
	fs.StringVar(&c.profilePath, "profile", "profile.yaml", "caminho do profile.yaml")
	fs.Usage = func() { c.printUsage(c.stderr) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	rest := fs.Args()
	if len(rest) == 0 {
		c.printUsage(c.stderr)
		return exitUsage
	}
	cmd, ok := findCommand(rest[0])
	if !ok {
		fmt.Fprintf(c.stderr, "cockpit: comando desconhecido %q\n\n", rest[0])
		c.printUsage(c.stderr)
		return exitUsage
	}
	if c.ctx == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		c.ctx = ctx
	}
	err := cmd.run(c, rest[1:])
	var ue *usageError
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprintf(c.stdout, "uso: cockpit %s %s\n\n%s\n", cmd.name, cmd.args, cmd.summary)
		return exitOK
	case errors.As(err, &ue):
		fmt.Fprintf(c.stderr, "cockpit %s: %s\nuso: cockpit %s %s\n", cmd.name, ue.msg, cmd.name, cmd.args)
		return exitUsage
	default:
		fmt.Fprintf(c.stderr, "cockpit %s: %v\n", cmd.name, err)
		return exitRuntime
	}
}

func (c *cli) printUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: cockpit [-config config.yaml] [-profile profile.yaml] <comando> [args]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "comandos:")
	width := 0
	for _, cmd := range commands {
		width = max(width, len(cmd.name))
	}
	for _, cmd := range commands {
		fmt.Fprintf(w, "  %-*s  %s\n", width, cmd.name, cmd.summary)
	}
}

func cmdHelp(c *cli, args []string) error {
	if len(args) == 1 {
		if cmd, ok := findCommand(args[0]); ok {
			fmt.Fprintf(c.stdout, "uso: cockpit %s %s\n\n%s\n", cmd.name, cmd.args, cmd.summary)
			return nil
		}
		return usagef("comando desconhecido %q", args[0])
	}
	c.printUsage(c.stdout)
	return nil
}

// newFlags returns a flag set for a subcommand that reports errors through
// usageError.
func (c *cli) newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse parses flags anywhere among the positional arguments, so both
// `job <id> -x` and `job -x <id>` work. Everything after "--" is positional.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		n := len(args)
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usagef("%v", err)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		// fs.Parse stops at the first non-flag, or right after "--".
		if consumed := n - len(rest); consumed > 0 && args[consumed-1] == "--" {
			return append(pos, rest...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// openApp opens the App. Commands that score need the profile; the others
// work with an empty one.
func (c *cli) openApp(needProfile bool) (*app.App, error) {
	a, err := app.Open(c.configPath, c.profilePath, !needProfile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w (rode `cockpit init` e preencha o profile.yaml)", err)
		}
		return nil, err
	}
	c.setup(a)
	return a, nil
}

func (c *cli) setup(a *app.App) {
	a.Now = c.now
	if c.client != nil {
		a.Client = c.client
	}
}

func (c *cli) notifiers(a *app.App) notify.Notifier {
	if c.notifier != nil {
		return c.notifier
	}
	if n := notify.FromConfig(a.Config, c.getenv); len(n) > 0 {
		return n
	}
	return nil
}

// sortedKeys returns the keys of m, sorted.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// oneLine collapses whitespace so a value fits a table cell.
func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if max > 0 && len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}
