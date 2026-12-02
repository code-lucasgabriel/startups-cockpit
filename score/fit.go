// Package score computes a deterministic, explainable fit (section 8 of the
// plan) and per-job readiness (section 9) for an already-normalized job.
//
// Nothing here does I/O or depends on the normalizer: the input is a
// model.Job and the user's profile, the output is a model.Score whose
// Breakdown explains every point of the fit.
package score

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Component names, in the order they appear in Breakdown.Components.
const (
	ComponentSkills       = "skills"
	ComponentFamily       = "family"
	ComponentGoals        = "goals"
	ComponentSeniority    = "seniority"
	ComponentCompensation = "compensation"
)

// Hard filter codes. Every entry of Score.HardFilterFails starts with one
// of them followed by ": ".
const (
	FilterEligibility = "eligibility"
	FilterSalary      = "salary"
	FilterSeniority   = "seniority"
	FilterContract    = "contract"
	FilterTimezone    = "timezone"
	FilterCompany     = "company"
	FilterRole        = "role"
	FilterFamily      = "family"
	FilterExperience  = "experience"
)

// Goal ids understood by the scorer. Any other goal in the profile counts
// as unmet.
const (
	GoalInternationalCompany = "international_company"
	GoalUSDPay               = "usd_pay"
	GoalEarlyStage           = "early_stage"
	GoalWeb3Infra            = "web3_infra"
	GoalOpenSource           = "open_source"
)

// Tag conventions set by the normalizer on model.Job.Tags.
const (
	tagHQBrazil   = "hq:BR"
	tagEarlyStage = "early-stage"
	tagWeb3       = "web3"
	tagOpenSource = "open-source"
	tagTZPrefix   = "tz:"
)

// experienceSlack is how many years short of a job's stated requirement
// still counts: requirements are often soft.
const experienceSlack = 2

// neutral is the subscore used when there is nothing to judge.
const neutral = 0.5

// fallbackUTCOffset is the offset of America/Sao_Paulo, used when the
// profile timezone is empty or cannot be loaded.
const fallbackUTCOffset = -3.0

// now is the clock used to resolve the user's current UTC offset.
// Tests replace it.
var now = time.Now

// Fit applies the hard filters (8.1), computes the subscores (8.2) and the
// final fit (8.3) using cfg.Weights. The fit is computed even when a hard
// filter fails, so it can still be shown; Score.Passed() reports the
// filter outcome. A nil profile is treated as an empty one.
func Fit(job model.Job, p *profile.Profile, cfg profile.Config) model.Score {
	if p == nil {
		p = &profile.Profile{}
	}
	w := cfg.Weights
	if w == (profile.Weights{}) {
		w = profile.DefaultWeights
	}
	floor := p.FloorUSDYear(cfg.FX["BRL"])

	if job.Family == "" {
		// Jobs stored before a dictionary update get the current rules.
		job.Family = normalize.Family(job.Title)
	}
	s := model.Score{JobID: job.ID}
	s.HardFilterFails, s.VerifyLocation = hardFilters(job, p, floor)

	sk := skillsScore(job, p)
	fam, famDetail := familyScore(job, p)
	goals := goalsScore(job, p)
	sen, senDetail := seniorityScore(job, p)
	comp, compDetail := compensationScore(job, floor)

	comps := []model.Component{
		component(ComponentSkills, sk.value, w.Skills, sk.detail),
		component(ComponentFamily, fam, w.Family, famDetail),
		component(ComponentGoals, goals.value, w.Goals, goals.detail),
		component(ComponentSeniority, sen, w.Seniority, senDetail),
		component(ComponentCompensation, comp, w.Compensation, compDetail),
	}
	var total float64
	for _, c := range comps {
		total += c.Weighted
	}
	s.Fit = int(math.Round(100 * total))
	s.Breakdown = model.Breakdown{
		Components:    comps,
		SkillsMatched: sk.matched,
		SkillsWeak:    sk.weak,
		SkillsMissing: sk.missing,
		GoalsMet:      goals.met,
		GoalsUnmet:    goals.unmet,
	}
	s.Breakdown.Summary = summary(sk, goals)
	return s
}

func component(name string, value, weight float64, detail string) model.Component {
	return model.Component{Name: name, Value: value, Weight: weight, Weighted: value * weight, Detail: detail}
}

// hardFilters returns the reasons the job fails, in a stable order, and
// whether its location must be checked by hand.
func hardFilters(job model.Job, p *profile.Profile, floor float64) (fails []string, verify bool) {
	switch job.BrazilEligible {
	case model.EligibleNo:
		fails = append(fails, FilterEligibility+": vaga não elegível do Brasil")
	case model.EligibleYes:
	default: // unknown or not set: passes, flagged for manual check
		verify = true
	}

	if job.SalaryMaxUSDYear > 0 && floor > 0 && float64(job.SalaryMaxUSDYear) < floor {
		fails = append(fails, fmt.Sprintf("%s: teto de US$ %d/ano abaixo do piso de US$ %.0f/ano",
			FilterSalary, job.SalaryMaxUSDYear, floor))
	}

	if job.Seniority != "" && len(p.Seniority.Accept) > 0 && !slices.Contains(p.Seniority.Accept, job.Seniority) {
		fails = append(fails, fmt.Sprintf("%s: %s fora da faixa aceita (%s)",
			FilterSeniority, job.Seniority, joinSeniority(p.Seniority.Accept)))
	}

	if job.ContractType != "" && len(p.Compensation.Contracts) > 0 && !containsFold(p.Compensation.Contracts, job.ContractType) {
		fails = append(fails, fmt.Sprintf("%s: contrato %s não aceito (%s)",
			FilterContract, job.ContractType, strings.Join(p.Compensation.Contracts, ", ")))
	}

	if maxDiff := p.Location.MaxTZDiffHours; maxDiff > 0 {
		user := userUTCOffset(p.Location.Timezone)
		for _, off := range jobTZOffsets(job.Tags) {
			if diff := math.Abs(off - user); diff > maxDiff {
				fails = append(fails, fmt.Sprintf("%s: fuso UTC%s está a %sh do seu (máx. %sh)",
					FilterTimezone, fmtOffset(off), fmtNum(diff), fmtNum(maxDiff)))
				break
			}
		}
	}

	if !normalize.IsEngineeringRole(job.Title) {
		fails = append(fails, FilterRole+": não parece vaga de engenharia de software")
	} else if job.Family != "" && len(p.TargetFamilies) > 0 && p.TargetFamilies[job.Family] <= 0 {
		fails = append(fails, fmt.Sprintf("%s: %s não está entre as áreas que você quer", FilterFamily, job.Family))
	}

	if have := p.YearsExperience; have > 0 {
		if need := normalize.MinYears(job.Description); float64(need) > have+experienceSlack {
			fails = append(fails, fmt.Sprintf("%s: pede %d+ anos de experiência, você tem %s",
				FilterExperience, need, fmtNum(have)))
		}
	}

	if containsFold(p.Companies.Blocked, job.CompanyID) || containsFold(p.Companies.Blocked, job.Company) {
		fails = append(fails, FilterCompany+": empresa bloqueada")
	}
	return fails, verify
}

// userUTCOffset returns the current UTC offset in hours of an IANA zone,
// or fallbackUTCOffset when tz is empty or unknown.
func userUTCOffset(tz string) float64 {
	if tz == "" {
		return fallbackUTCOffset
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return fallbackUTCOffset
	}
	_, sec := now().In(loc).Zone()
	return float64(sec) / 3600
}

// jobTZOffsets parses every "tz:<hours>" tag. Malformed tags are ignored.
func jobTZOffsets(tags []string) []float64 {
	var out []float64
	for _, t := range tags {
		v, ok := strings.CutPrefix(t, tagTZPrefix)
		if !ok {
			continue
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		out = append(out, f)
	}
	return out
}

type skillsResult struct {
	value                  float64
	detail                 string
	matched, weak, missing []string
	matchedL, weakL        []int    // levels, parallel to matched/weak
	avoided                []string // skills the job asks for that the profile avoids
}

// Penalties on the skills subscore for each skill the job asks for that the
// profile lists in avoid_skills. A required skill weighs more than a
// nice-to-have one; the subscore never goes below 0.
const (
	avoidPenaltyRequired = 0.5
	avoidPenaltyNice     = 0.25
)

// skillsScore implements 8.2:
//
//	skills = 0.8 · avg(level_req/3) + 0.2 · avg(level_nice/3)
//
// Resolved ambiguities:
//   - no nice-to-have skills: the required term takes the full weight
//     (skills = avg required), so a job is not penalized for omitting them;
//   - no required but some nice skills: symmetric, skills = avg nice;
//   - no skills at all: neutral 0.5.
func skillsScore(job model.Job, p *profile.Profile) skillsResult {
	var r skillsResult
	req, nice := job.SkillsRequired, job.SkillsNice
	avgReq, avgNice := avgLevel(req, p), avgLevel(nice, p)
	switch {
	case len(req) == 0 && len(nice) == 0:
		r.value = neutral
		r.detail = "vaga sem skills detectadas: neutro"
	case len(nice) == 0:
		r.value = avgReq
		r.detail = fmt.Sprintf("exigidas %.2f (sem desejáveis)", avgReq)
	case len(req) == 0:
		r.value = avgNice
		r.detail = fmt.Sprintf("desejáveis %.2f (sem exigidas)", avgNice)
	default:
		r.value = 0.8*avgReq + 0.2*avgNice
		r.detail = fmt.Sprintf("0.8·exigidas %.2f + 0.2·desejáveis %.2f", avgReq, avgNice)
	}
	avoidSkills(&r, req, nice, p)

	seen := map[string]bool{}
	for _, name := range append(slices.Clone(req), nice...) {
		if seen[name] {
			continue
		}
		seen[name] = true
		switch lvl := skillLevel(p, name); {
		case lvl >= 2:
			r.matched = append(r.matched, name)
			r.matchedL = append(r.matchedL, lvl)
		case lvl == 1:
			r.weak = append(r.weak, name)
			r.weakL = append(r.weakL, lvl)
		default:
			r.missing = append(r.missing, name)
		}
	}
	return r
}

// avoidSkills lowers the skills subscore for every skill the job asks for
// that the profile avoids, and says so in the detail.
func avoidSkills(r *skillsResult, req, nice []string, p *profile.Profile) {
	if len(p.AvoidSkills) == 0 {
		return
	}
	var penalty float64
	seen := map[string]bool{}
	for i, list := range [][]string{req, nice} {
		for _, name := range list {
			if seen[name] || !p.Avoids(name) {
				continue
			}
			seen[name] = true
			r.avoided = append(r.avoided, name)
			if i == 0 {
				penalty += avoidPenaltyRequired
			} else {
				penalty += avoidPenaltyNice
			}
		}
	}
	if penalty == 0 {
		return
	}
	r.value = max(r.value-penalty, 0)
	r.detail += fmt.Sprintf("; evita %s: −%.2f", strings.Join(r.avoided, ", "), penalty)
}

func avgLevel(skills []string, p *profile.Profile) float64 {
	if len(skills) == 0 {
		return 0
	}
	var sum float64
	for _, s := range skills {
		sum += float64(skillLevel(p, s)) / 3
	}
	return sum / float64(len(skills))
}

// skillLevel looks the skill up as given, then lowercased, clamped to 0-3.
func skillLevel(p *profile.Profile, name string) int {
	lvl := p.SkillLevel(name)
	if lvl == 0 {
		lvl = p.SkillLevel(strings.ToLower(name))
	}
	return min(max(lvl, 0), 3)
}

// familyScore is target_families[job.family], 0 when absent.
func familyScore(job model.Job, p *profile.Profile) (float64, string) {
	if job.Family == "" {
		return 0, "família não detectada"
	}
	v, ok := p.TargetFamilies[job.Family]
	if !ok {
		return 0, fmt.Sprintf("%s fora das famílias-alvo", job.Family)
	}
	return v, fmt.Sprintf("%s = %s", job.Family, fmtNum(v))
}

type goalsResult struct {
	value      float64
	detail     string
	met, unmet []string
}

// goalsScore is Σ(weight·met)/Σ(weight) over the profile goals, iterated
// in sorted order so the breakdown is stable. No goals, or goals whose
// weights sum to zero, give neutral 0.5.
func goalsScore(job model.Job, p *profile.Profile) goalsResult {
	var r goalsResult
	names := make([]string, 0, len(p.Goals))
	for n := range p.Goals {
		names = append(names, n)
	}
	// Highest weight first, then by name: the most important goals lead.
	slices.SortFunc(names, func(a, b string) int {
		if p.Goals[a] != p.Goals[b] {
			if p.Goals[a] > p.Goals[b] {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	var num, den float64
	for _, n := range names {
		w := p.Goals[n]
		den += w
		if goalMet(job, n) {
			num += w
			r.met = append(r.met, n)
		} else {
			r.unmet = append(r.unmet, n)
		}
	}
	if den <= 0 {
		r.value = neutral
		r.detail = "sem metas no perfil: neutro"
		return r
	}
	r.value = num / den
	r.detail = fmt.Sprintf("%.2f/%.2f", num, den)
	return r
}

func goalMet(job model.Job, goal string) bool {
	switch goal {
	case GoalInternationalCompany:
		return !hasTag(job.Tags, tagHQBrazil)
	case GoalUSDPay:
		return strings.EqualFold(job.Currency, "USD") ||
			strings.EqualFold(job.ContractType, model.ContractContractor) ||
			strings.EqualFold(job.ContractType, model.ContractEOR)
	case GoalEarlyStage:
		return hasTag(job.Tags, tagEarlyStage)
	case GoalWeb3Infra:
		return hasTag(job.Tags, tagWeb3) || job.Family == model.FamilyWeb3
	case GoalOpenSource:
		return hasTag(job.Tags, tagOpenSource)
	}
	return false
}

// seniorityScore: 1.0 same level, 0.7 one above, 0.5 one below, 0.2 two
// or more away, 0.5 when either side is unknown.
func seniorityScore(job model.Job, p *profile.Profile) (float64, string) {
	jr, ur := job.Seniority.Rank(), p.Seniority.Current.Rank()
	if jr < 0 {
		return neutral, "senioridade não informada"
	}
	if ur < 0 {
		return neutral, "senioridade atual não definida no perfil"
	}
	switch d := jr - ur; {
	case d == 0:
		return 1.0, fmt.Sprintf("%s = atual", job.Seniority)
	case d == 1:
		return 0.7, fmt.Sprintf("%s = um acima de %s", job.Seniority, p.Seniority.Current)
	case d == -1:
		return 0.5, fmt.Sprintf("%s = um abaixo de %s", job.Seniority, p.Seniority.Current)
	default:
		return 0.2, fmt.Sprintf("%s = %d níveis de %s", job.Seniority, abs(d), p.Seniority.Current)
	}
}

// compensationScore: 0.5 when the max salary is not informed; otherwise
// clamp((max − floor)/floor, 0, 1), or 1.0 when the profile has no floor.
func compensationScore(job model.Job, floor float64) (float64, string) {
	if job.SalaryMaxUSDYear <= 0 {
		return neutral, "salário não informado"
	}
	if floor <= 0 {
		return 1.0, fmt.Sprintf("máx US$ %d/ano, sem piso no perfil", job.SalaryMaxUSDYear)
	}
	raw := (float64(job.SalaryMaxUSDYear) - floor) / floor
	return min(max(raw, 0), 1), fmt.Sprintf("máx US$ %d/ano vs piso US$ %.0f/ano → %.2f",
		job.SalaryMaxUSDYear, floor, raw)
}

// summary renders the human explanation, e.g.
// "Batem: go (3), kubernetes (2). Fracas: terraform (1). Faltam: rust.
// Meta não atendida: web3 infra."
func summary(sk skillsResult, g goalsResult) string {
	var parts []string
	if len(sk.matched) > 0 {
		parts = append(parts, "Batem: "+withLevels(sk.matched, sk.matchedL)+".")
	}
	if len(sk.weak) > 0 {
		parts = append(parts, "Fracas: "+withLevels(sk.weak, sk.weakL)+".")
	}
	if len(sk.missing) > 0 {
		parts = append(parts, "Faltam: "+strings.Join(sk.missing, ", ")+".")
	}
	if len(sk.avoided) > 0 {
		parts = append(parts, "Evita: "+strings.Join(sk.avoided, ", ")+".")
	}
	if len(g.unmet) > 0 {
		label := "Meta não atendida: "
		if len(g.unmet) > 1 {
			label = "Metas não atendidas: "
		}
		names := make([]string, len(g.unmet))
		for i, n := range g.unmet {
			names[i] = strings.ReplaceAll(n, "_", " ")
		}
		parts = append(parts, label+strings.Join(names, ", ")+".")
	}
	return strings.Join(parts, " ")
}

func withLevels(names []string, levels []int) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = fmt.Sprintf("%s (%d)", n, levels[i])
	}
	return strings.Join(out, ", ")
}

func hasTag(tags []string, tag string) bool { return containsFold(tags, tag) }

func containsFold(list []string, s string) bool {
	if s == "" {
		return false
	}
	return slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(v, s) })
}

func joinSeniority(ss []model.Seniority) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return strings.Join(out, ", ")
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func fmtOffset(f float64) string {
	if f >= 0 {
		return "+" + fmtNum(f)
	}
	return fmtNum(f)
}

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}
