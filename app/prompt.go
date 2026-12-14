package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// SearchPromptCompanies is how many companies the search prompt asks for.
const SearchPromptCompanies = 15

// SearchPrompt is a message to paste into Claude Code, run from dir (the
// cockpit's folder). It describes what the profile looks for and asks
// Claude to find companies on the web that the automatic sources miss,
// add each with `cockpit company`, collect and show the feed. The cockpit
// then scores their jobs like any other, so the matching stays its own.
func (a *App) SearchPrompt(dir string) string {
	p := a.Profile
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("Quero que você encontre empresas com vagas para mim que o meu cockpit de vagas ainda não coleta, e adicione-as a ele.\n\n")
	w("O cockpit fica em %s. Rode os comandos a partir dessa pasta.\n\n", dir)

	w("## O que eu procuro\n\n")
	w("- Moro no Brasil (fuso %s) e trabalho remoto. Diferença de fuso aceitável: até %g horas.\n", p.Location.Timezone, p.Location.MaxTZDiffHours)
	if len(p.Seniority.Accept) > 0 {
		var lv []string
		for _, s := range p.Seniority.Accept {
			lv = append(lv, string(s))
		}
		w("- Nível: hoje %s; aceito %s. %s\n", p.Seniority.Current, strings.Join(lv, ", "), yearsText(p.YearsExperience))
	}
	if fams := weighted(p.TargetFamilies); len(fams) > 0 {
		w("- Áreas, da mais desejada para a menos: %s.\n", strings.Join(fams, ", "))
	}
	if goals := weighted(p.Goals); len(goals) > 0 {
		w("- Prefiro: %s.\n", strings.Join(goals, ", "))
	}
	if sk := topSkills(p.Skills, 12); len(sk) > 0 {
		w("- Minhas skills mais fortes: %s.\n", strings.Join(sk, ", "))
	}
	if len(p.AvoidSkills) > 0 {
		w("- Evito vagas centradas em: %s.\n", strings.Join(p.AvoidSkills, ", "))
	}
	if len(p.Compensation.Contracts) > 0 {
		w("- Contratos aceitos: %s.\n", strings.Join(p.Compensation.Contracts, ", "))
	}
	if fl := floors(p.Compensation.Floor); fl != "" {
		w("- Salário mínimo: %s.\n", fl)
	}
	if len(p.Companies.Favorite) > 0 {
		w("- Empresas que eu já gosto (busque parecidas): %s.\n", strings.Join(p.Companies.Favorite, ", "))
	}
	if len(p.Companies.Blocked) > 0 {
		w("- Nunca sugira: %s.\n", strings.Join(p.Companies.Blocked, ", "))
	}

	w("\n## O que fazer\n\n")
	w("1. Pesquise na web %d empresas que contratam remoto quem mora no Brasil ou na América Latina (ou que contratam via EOR/contractor no mundo todo) e combinam com o perfil acima. Priorize startups que levantaram rodada nos últimos 18 meses, empresas open source e empresas de infraestrutura e ferramentas para devs. Fuja das que já são óbvias e muito grandes.\n", SearchPromptCompanies)
	w("2. Para cada uma, ache a página de vagas. Se ela usa Greenhouse (boards.greenhouse.io/<slug> ou job-boards.greenhouse.io/<slug>), Lever (jobs.lever.co/<slug>) ou Ashby (jobs.ashbyhq.com/<slug>), adicione ao cockpit:\n\n")
	w("   ./bin/cockpit company \"<Nome da empresa>\" -domain <site.com> -slug <slug do quadro>\n\n")
	w("   O comando confere o quadro e diz se a empresa entrou, se já estava no cockpit ou se não achou o quadro. Se já estava, troque por outra empresa.\n")
	w("3. Empresas com vagas boas em outro sistema (Workable, site próprio, Gupy etc.) o cockpit não coleta: não adicione, só liste no final com o link da vaga.\n")
	w("4. Depois de adicionar, rode `./bin/cockpit collect greenhouse lever ashby` (leva alguns minutos) e então `./bin/cockpit feed -limit 20`.\n")
	w("5. No fim, me diga: quais empresas entraram e por que cada uma combina comigo, quantas vagas novas apareceram no feed, e a lista do passo 3.\n\n")
	w("Não invente slugs nem empresas: só adicione o que você viu na página de vagas. Não se candidate a nada e não mude nenhum arquivo do projeto.\n")
	return b.String()
}

// weighted lists the keys with a positive weight, heaviest first.
func weighted(m map[string]float64) []string {
	keys := slices.Collect(maps.Keys(m))
	slices.SortFunc(keys, func(x, y string) int {
		return cmp.Or(cmp.Compare(m[y], m[x]), cmp.Compare(x, y))
	})
	var out []string
	for _, k := range keys {
		if m[k] > 0 {
			out = append(out, strings.ReplaceAll(k, "_", " "))
		}
	}
	return out
}

// topSkills lists up to n skills at level 2 or more, strongest first.
func topSkills(m map[string]profile.Skill, n int) []string {
	keys := slices.Collect(maps.Keys(m))
	slices.SortFunc(keys, func(x, y string) int {
		return cmp.Or(cmp.Compare(m[y].Level, m[x].Level), cmp.Compare(x, y))
	})
	var out []string
	for _, k := range keys {
		if m[k].Level >= 2 && len(out) < n {
			out = append(out, k)
		}
	}
	return out
}

func yearsText(y float64) string {
	if y <= 0 {
		return ""
	}
	return fmt.Sprintf("Tenho %g ano(s) de experiência: ignore vagas que pedem muito mais.", y)
}

func floors(f map[string]float64) string {
	var parts []string
	if v := f["USD_month"]; v > 0 {
		parts = append(parts, fmt.Sprintf("US$ %g/mês", v))
	}
	if v := f["BRL_month"]; v > 0 {
		parts = append(parts, fmt.Sprintf("R$ %g/mês", v))
	}
	return strings.Join(parts, " ou ")
}
