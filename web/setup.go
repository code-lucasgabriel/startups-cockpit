package web

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/cv"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// The setup page is the first-run flow (plan section 3, "Setup"): it reads
// the CV, suggests skills and seniority from it, asks for goals, and writes
// profile.yaml. It is also where the profile is edited later.

// blankSkillRows is how many empty skill rows the form offers for additions.
const blankSkillRows = 6

// weightOptions is the scale used for goals.
var weightOptions = []weightOption{
	{"0", "tanto faz"}, {"0.3", "seria bom"}, {"0.6", "importante"}, {"1", "essencial"},
}

// familyOptions is the scale used for job families. "Não quero" filters
// the family's jobs out of the feed.
var familyOptions = []weightOption{
	{"0", "não quero"}, {"0.5", "aceito"}, {"1", "quero"},
}

// familyLabels say what each family means.
var familyLabels = map[string]string{
	model.FamilyPlatform: "Plataforma: ferramentas e serviços internos para outros devs",
	model.FamilyInfra:    "Infra / SRE / DevOps: nuvem, confiabilidade, observabilidade",
	model.FamilyDevtools: "Devtools: produtos para desenvolvedores, CI/CD, compiladores",
	model.FamilyBackend:  "Backend: APIs, serviços, full-stack com foco no servidor",
	model.FamilyData:     "Dados / ML: pipelines, engenharia de dados, MLOps",
	model.FamilyFrontend: "Frontend: interfaces web",
	model.FamilyWeb3:     "Web3: blockchain, smart contracts, protocolos",
	model.FamilyMobile:   "Mobile: iOS, Android, React Native, Flutter",
}

type familyRow struct{ ID, Label string }

func familyRows() []familyRow {
	out := make([]familyRow, 0, len(families))
	for _, f := range families {
		out = append(out, familyRow{f, familyLabels[f]})
	}
	return out
}

type weightOption struct{ Value, Label string }

// goalQuestions are the goals the scorer understands, asked as questions.
var goalQuestions = []goalQuestion{
	{"international_company", "Trabalhar para empresa de fora do Brasil"},
	{"usd_pay", "Receber em dólar (contractor, EOR ou salário em USD)"},
	{"early_stage", "Startup em estágio inicial (seed, série A, YC)"},
	{"web3_infra", "Infraestrutura de web3 / blockchain"},
	{"open_source", "Empresa ou produto open source"},
}

type goalQuestion struct{ ID, Question string }

var contractOptions = []string{model.ContractContractor, model.ContractEOR, model.ContractPJ, model.ContractCLT}

// skillLevels explains the 0-3 scale the scorer uses.
var skillLevels = []weightOption{
	{"0", "0 · remover"}, {"1", "1 · já usei"}, {"2", "2 · uso no trabalho"}, {"3", "3 · domino"},
}

// seniorityLabels names the levels in Portuguese.
var seniorityLabels = map[model.Seniority]string{
	model.SeniorityIntern: "estágio", model.SeniorityJunior: "júnior", model.SeniorityMid: "pleno",
	model.SenioritySenior: "sênior", model.SeniorityStaff: "staff / principal",
}

type seniorityOption struct{ Value, Label string }

func seniorityOptions() []seniorityOption {
	out := make([]seniorityOption, 0, len(model.SeniorityOrder))
	for _, s := range model.SeniorityOrder {
		out = append(out, seniorityOption{string(s), seniorityLabels[s]})
	}
	return out
}

// Rows is the skills table: the skills so far plus empty rows to add more.
func (f setupForm) Rows() []skillField {
	rows := append([]skillField(nil), f.Skills...)
	for range blankSkillRows {
		rows = append(rows, skillField{Level: "1"})
	}
	return rows
}

type skillField struct {
	Name, Level, Years string
	Mentions           int // lines of the CV that mention it; 0 if not from the CV
}

// setupForm is the profile form as typed, so an error does not wipe it.
type setupForm struct {
	Name, LinkedIn, GitHub, Portfolio string
	Current                           string
	Accept, Currencies, Contracts     map[string]bool
	FloorUSD, FloorBRL, TZ, Years     string
	Families, Goals                   map[string]string
	Skills                            []skillField
	Favorite, Blocked                 string
	Avoid                             string // avoid_skills, comma separated
}

// cvSummary tells the person what was read from the CV.
type cvSummary struct {
	File      string
	Chars     int
	Skills    int
	Years     float64
	Seniority model.Seniority
	Families  []string
	SavedTo   string
}

type setupPage struct {
	base
	Onboarding  bool // the profile is still empty or the example
	ShowProfile bool // show the profile form (after the CV, or when editing)
	Editable    bool // there is a profile.yaml to write
	CV          *cvSummary
	CVError     string
	Form        setupForm
	Errors      map[string]string
	Seniorities []seniorityOption
	Levels      []weightOption
	Families    []familyRow
	Weights     []weightOption
	FamilyScale []weightOption
	Goals       []goalQuestion
	Contracts   []string
	Learn       learnPanel // what the dismissals taught
}

func (s *server) setupPage(f setupForm) setupPage {
	p := s.profile()
	return setupPage{
		base:        s.base("Perfil", "setup"),
		Onboarding:  p.NeedsOnboarding(),
		ShowProfile: !p.NeedsOnboarding(),
		Editable:    s.d.ProfilePath != "",
		Form:        f,
		Seniorities: seniorityOptions(),
		Levels:      skillLevels,
		Families:    familyRows(),
		Weights:     weightOptions,
		FamilyScale: familyOptions,
		Goals:       goalQuestions,
		Contracts:   contractOptions,
		Learn:       s.loadLearn(p),
	}
}

func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	p := s.profile()
	var f setupForm
	if p.NeedsOnboarding() {
		f = defaultForm()
	} else {
		f = formFromProfile(p)
	}
	page := s.setupPage(f)
	page.Flash = flashes[r.URL.Query().Get("ok")]
	if r.URL.Query().Get("manual") != "" {
		page.ShowProfile = true
	}
	s.render(w, http.StatusOK, "setup", page)
}

// handleSetupCV reads the uploaded (or pasted) CV and shows the profile
// form prefilled with what it suggests. Nothing is saved to profile.yaml yet.
func (s *server) handleSetupCV(w http.ResponseWriter, r *http.Request) {
	p := s.profile()
	base := defaultForm()
	if !p.NeedsOnboarding() {
		base = formFromProfile(p)
	}
	page := s.setupPage(base)

	name, data, err := readCVUpload(r)
	if err != nil {
		page.CVError = err.Error()
		s.render(w, http.StatusUnprocessableEntity, "setup", page)
		return
	}
	text, err := cv.ExtractText(name, data)
	if err != nil {
		page.CVError = err.Error()
		s.render(w, http.StatusUnprocessableEntity, "setup", page)
		return
	}
	sug := cv.Analyze(text, nil, s.now())
	page.Form = mergeSuggestion(base, sug, p.NeedsOnboarding())
	page.ShowProfile = true
	page.CV = &cvSummary{File: name, Chars: len(text), Skills: len(sug.Skills), Years: sug.Years,
		Seniority: sug.Seniority, Families: sug.Families}
	if dir := s.d.DataDir; dir != "" {
		saved, err := saveCV(dir, name, data, text)
		if err != nil {
			page.CVError = "O CV foi lido, mas não foi possível guardar uma cópia: " + err.Error()
		}
		page.CV.SavedTo = saved
	}
	s.render(w, http.StatusOK, "setup", page)
}

// readCVUpload returns the uploaded file, or the pasted text as "cv.txt".
func readCVUpload(r *http.Request) (string, []byte, error) {
	if r.MultipartForm != nil {
		if fhs := r.MultipartForm.File["cv"]; len(fhs) > 0 && fhs[0].Size > 0 {
			fh := fhs[0]
			if fh.Size > cv.MaxBytes {
				return "", nil, fmt.Errorf("o CV deve ter no máximo %d MB", cv.MaxBytes>>20)
			}
			f, err := fh.Open()
			if err != nil {
				return "", nil, err
			}
			defer f.Close()
			data, err := io.ReadAll(io.LimitReader(f, cv.MaxBytes+1))
			if err != nil {
				return "", nil, err
			}
			return filepath.Base(fh.Filename), data, nil
		}
	}
	if t := strings.TrimSpace(r.FormValue("cv_text")); t != "" {
		return "cv.txt", []byte(t), nil
	}
	return "", nil, errNoCV
}

// userMsg is an error whose text is shown as is on the page.
type userMsg string

func (m userMsg) Error() string { return string(m) }

const errNoCV = userMsg("Envie o arquivo do CV (PDF ou texto) ou cole o texto dele.")

// saveCV keeps a private copy of the CV next to the database (plan P7:
// local-first). It returns the folder it wrote to.
func saveCV(dataDir, name string, data []byte, text string) (string, error) {
	dir := filepath.Join(dataDir, ".cockpit", "cv")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		ext = ".txt"
	}
	if err := os.WriteFile(filepath.Join(dir, "cv"+ext), data, 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "cv.extracted.txt"), []byte(text), 0o600); err != nil {
		return "", err
	}
	return dir, nil
}

// handleSaveProfile validates the form, writes profile.yaml and rescores.
func (s *server) handleSaveProfile(w http.ResponseWriter, r *http.Request) {
	f := formFromRequest(r)
	page := s.setupPage(f)
	page.ShowProfile = true
	if s.d.ProfilePath == "" {
		page.Errors = map[string]string{"form": "Este servidor não tem um profile.yaml para gravar."}
		s.render(w, http.StatusUnprocessableEntity, "setup", page)
		return
	}
	p, errs := profileFromForm(f, s.profile())
	if len(errs) > 0 {
		page.Errors = errs
		s.render(w, http.StatusUnprocessableEntity, "setup", page)
		return
	}
	if err := s.saveProfile(p); err != nil {
		page.Errors = map[string]string{"form": err.Error()}
		s.render(w, http.StatusUnprocessableEntity, "setup", page)
		return
	}
	if s.d.OnProfileSaved != nil {
		if err := s.d.OnProfileSaved(p); err != nil {
			s.serverError(w, fmt.Errorf("perfil salvo, mas o recálculo dos scores falhou: %w", err))
			return
		}
	}
	redirect(w, r, "/?ok=profile")
}

// defaultForm is the starting point for a new person: nothing about them,
// sensible defaults for the rest.
func defaultForm() setupForm {
	f := setupForm{
		Accept:     map[string]bool{},
		Currencies: map[string]bool{"USD": true, "BRL": true},
		Contracts:  map[string]bool{},
		TZ:         "5",
		Families:   map[string]string{},
		Goals:      map[string]string{},
	}
	for _, c := range contractOptions {
		f.Contracts[c] = true
	}
	for _, g := range goalQuestions {
		f.Goals[g.ID] = "0.6"
	}
	for _, fam := range families {
		f.Families[fam] = "0"
	}
	return f
}

// fmtWeight snaps v to the nearest option, so a hand-edited weight still
// shows as one of the choices.
func fmtWeight(v float64, opts []weightOption) string {
	best, bestD := "0", 2.0
	for _, o := range opts {
		ov, _ := strconv.ParseFloat(o.Value, 64)
		if d := abs(ov - v); d < bestD {
			best, bestD = o.Value, d
		}
	}
	return best
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func fmtFloat(v float64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// formFromProfile fills the form from a saved profile.
func formFromProfile(p *profile.Profile) setupForm {
	f := defaultForm()
	f.Name = p.Name
	f.LinkedIn, f.GitHub, f.Portfolio = p.Links["linkedin"], p.Links["github"], p.Links["portfolio"]
	f.Current = string(p.Seniority.Current)
	for _, s := range p.Seniority.Accept {
		f.Accept[string(s)] = true
	}
	if len(p.Compensation.Currencies) > 0 {
		f.Currencies = map[string]bool{}
		for _, c := range p.Compensation.Currencies {
			f.Currencies[c] = true
		}
	}
	if len(p.Compensation.Contracts) > 0 {
		f.Contracts = map[string]bool{}
		for _, c := range p.Compensation.Contracts {
			f.Contracts[c] = true
		}
	}
	f.FloorUSD = fmtFloat(p.Compensation.Floor["USD_month"])
	f.FloorBRL = fmtFloat(p.Compensation.Floor["BRL_month"])
	f.TZ = fmtFloat(p.Location.MaxTZDiffHours)
	f.Years = fmtFloat(p.YearsExperience)
	for fam, w := range p.TargetFamilies {
		f.Families[fam] = fmtWeight(w, familyOptions)
	}
	for g, w := range p.Goals {
		f.Goals[g] = fmtWeight(w, weightOptions)
	}
	names := make([]string, 0, len(p.Skills))
	for n := range p.Skills {
		names = append(names, n)
	}
	slices.SortFunc(names, func(a, b string) int {
		if la, lb := p.Skills[a].Level, p.Skills[b].Level; la != lb {
			return lb - la
		}
		return strings.Compare(a, b)
	})
	for _, n := range names {
		sk := p.Skills[n]
		f.Skills = append(f.Skills, skillField{Name: n, Level: strconv.Itoa(sk.Level), Years: fmtFloat(sk.Years)})
	}
	f.Favorite = strings.Join(p.Companies.Favorite, ", ")
	f.Blocked = strings.Join(p.Companies.Blocked, ", ")
	f.Avoid = strings.Join(p.AvoidSkills, ", ")
	return f
}

// mergeSuggestion adds what the CV suggests to the form. On first run the
// CV decides name, seniority and families; when editing, it only fills gaps
// and adds skills the profile does not have yet.
func mergeSuggestion(f setupForm, sug cv.Suggestion, firstRun bool) setupForm {
	if sug.Name != "" && (firstRun || f.Name == "") {
		f.Name = sug.Name
	}
	if f.LinkedIn == "" {
		f.LinkedIn = sug.Links["linkedin"]
	}
	if f.GitHub == "" {
		f.GitHub = sug.Links["github"]
	}
	if sug.Years > 0 && (firstRun || f.Years == "") {
		f.Years = fmtFloat(sug.Years)
	}
	if sug.Seniority != "" && (firstRun || f.Current == "") {
		f.Current = string(sug.Seniority)
		f.Accept = map[string]bool{string(sug.Seniority): true}
		if r := sug.Seniority.Rank(); r >= 0 && r+1 < len(model.SeniorityOrder) {
			f.Accept[string(model.SeniorityOrder[r+1])] = true
		}
	}
	if firstRun {
		for _, fam := range sug.Families {
			f.Families[fam] = "1"
		}
	}
	have := map[string]bool{}
	for _, sk := range f.Skills {
		have[sk.Name] = true
	}
	for _, sk := range sug.Skills {
		if have[sk.Name] {
			continue
		}
		f.Skills = append(f.Skills, skillField{Name: sk.Name, Level: strconv.Itoa(sk.Level), Mentions: sk.Mentions})
	}
	return f
}

// formFromRequest reads the posted profile form.
func formFromRequest(r *http.Request) setupForm {
	pf := r.PostForm
	f := setupForm{
		Name: strings.TrimSpace(pf.Get("name")), LinkedIn: strings.TrimSpace(pf.Get("linkedin")),
		GitHub: strings.TrimSpace(pf.Get("github")), Portfolio: strings.TrimSpace(pf.Get("portfolio")),
		Current: pf.Get("current"),
		Accept:  set(pf["accept"]), Currencies: set(pf["currency"]), Contracts: set(pf["contract"]),
		FloorUSD: strings.TrimSpace(pf.Get("floor_usd")), FloorBRL: strings.TrimSpace(pf.Get("floor_brl")),
		TZ: strings.TrimSpace(pf.Get("tz")), Years: strings.TrimSpace(pf.Get("years")),
		Families: map[string]string{}, Goals: map[string]string{},
		Favorite: pf.Get("favorite"), Blocked: pf.Get("blocked"), Avoid: pf.Get("avoid"),
	}
	for _, fam := range families {
		f.Families[fam] = pf.Get("family_" + fam)
	}
	for _, g := range goalQuestions {
		f.Goals[g.ID] = pf.Get("goal_" + g.ID)
	}
	names, levels, yrs := pf["skill_name"], pf["skill_level"], pf["skill_years"]
	for i, n := range names {
		sf := skillField{Name: strings.TrimSpace(n)}
		if i < len(levels) {
			sf.Level = levels[i]
		}
		if i < len(yrs) {
			sf.Years = strings.TrimSpace(yrs[i])
		}
		if sf.Name != "" {
			f.Skills = append(f.Skills, sf)
		}
	}
	return f
}

func set(vals []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range vals {
		m[v] = true
	}
	return m
}

// canonicalSkill maps what the person typed to the dictionary's name
// ("Golang" → "go", "Postgres" → "postgresql"); unknown skills stay as typed,
// lowercased.
func canonicalSkill(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	req, nice := normalize.ExtractSkills(name, nil)
	if all := append(req, nice...); len(all) == 1 {
		return all[0]
	}
	return n
}

// profileFromForm validates the form and builds the profile. Fields the form
// does not show (timezone, companies' extra fields) are kept from prev.
func profileFromForm(f setupForm, prev *profile.Profile) (*profile.Profile, map[string]string) {
	errs := map[string]string{}
	p := &profile.Profile{}
	p.Location = prev.Location
	if p.Location.Country == "" {
		p.Location.Country = "BR"
	}
	if p.Location.Timezone == "" {
		p.Location.Timezone = "America/Sao_Paulo"
	}

	p.Name = f.Name
	if p.Name == "" || p.Name == profile.ExampleName {
		errs["name"] = "Informe seu nome."
	}
	p.Links = map[string]string{}
	for k, v := range prev.Links {
		if k != "linkedin" && k != "github" && k != "portfolio" {
			p.Links[k] = v
		}
	}
	for k, v := range map[string]string{"linkedin": f.LinkedIn, "github": f.GitHub, "portfolio": f.Portfolio} {
		if v == "" {
			continue
		}
		if !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
			errs["links"] = "Os links devem começar com https://."
			continue
		}
		p.Links[k] = v
	}

	cur := model.Seniority(f.Current)
	if cur.Rank() < 0 {
		errs["current"] = "Escolha sua senioridade atual."
	}
	p.Seniority.Current = cur
	for _, s := range model.SeniorityOrder {
		if f.Accept[string(s)] {
			p.Seniority.Accept = append(p.Seniority.Accept, s)
		}
	}
	if len(p.Seniority.Accept) == 0 {
		errs["accept"] = "Marque ao menos uma senioridade que você aceita."
	}

	for _, c := range []string{"USD", "BRL"} {
		if f.Currencies[c] {
			p.Compensation.Currencies = append(p.Compensation.Currencies, c)
		}
	}
	if len(p.Compensation.Currencies) == 0 {
		errs["currency"] = "Marque ao menos uma moeda."
	}
	for _, c := range contractOptions {
		if f.Contracts[c] {
			p.Compensation.Contracts = append(p.Compensation.Contracts, c)
		}
	}
	if len(p.Compensation.Contracts) == 0 {
		errs["contract"] = "Marque ao menos um tipo de contrato."
	}
	p.Compensation.Floor = map[string]float64{}
	for key, raw := range map[string]string{"USD_month": f.FloorUSD, "BRL_month": f.FloorBRL} {
		v, ok := parseAmount(raw)
		if !ok || v < 0 {
			errs["floor"] = "Pisos salariais devem ser números (ex.: 3000 ou 9.000)."
			continue
		}
		if v > 0 {
			p.Compensation.Floor[key] = v
		}
	}
	if f.TZ != "" {
		tz, err := strconv.ParseFloat(strings.ReplaceAll(f.TZ, ",", "."), 64)
		if err != nil || tz < 0 || tz > 12 {
			errs["tz"] = "Diferença de fuso deve ser de 0 a 12 horas."
		}
		p.Location.MaxTZDiffHours = tz
	}

	if f.Years == "" {
		errs["years"] = "Informe seus anos de experiência (pode ser aproximado)."
	} else if y, err := strconv.ParseFloat(strings.ReplaceAll(f.Years, ",", "."), 64); err != nil || y < 0 || y > 60 {
		errs["years"] = "Anos de experiência devem ser um número de 0 a 60."
	} else {
		p.YearsExperience = y
	}

	p.TargetFamilies = map[string]float64{}
	for fam, raw := range f.Families {
		if w, ok := weightValue(raw, familyOptions); ok && w > 0 {
			p.TargetFamilies[fam] = w
		}
	}
	if len(p.TargetFamilies) == 0 {
		errs["families"] = "Marque ao menos uma área como \"quero\" ou \"aceito\"."
	}
	p.Goals = map[string]float64{}
	for g, raw := range f.Goals {
		if w, ok := weightValue(raw, weightOptions); ok && w > 0 {
			p.Goals[g] = w
		}
	}

	p.Skills = map[string]profile.Skill{}
	for _, sf := range f.Skills {
		name := canonicalSkill(sf.Name)
		lvl, err := strconv.Atoi(sf.Level)
		if err != nil || lvl < 0 || lvl > 3 {
			errs["skills"] = fmt.Sprintf("Nível de %q deve ser de 0 a 3.", sf.Name)
			continue
		}
		var yrs float64
		if sf.Years != "" {
			yrs, err = strconv.ParseFloat(strings.ReplaceAll(sf.Years, ",", "."), 64)
			if err != nil || yrs < 0 || yrs > 50 {
				errs["skills"] = fmt.Sprintf("Anos de %q devem ser um número de 0 a 50.", sf.Name)
				continue
			}
		}
		if lvl == 0 {
			continue // level 0 is the same as not having the skill
		}
		if old, ok := p.Skills[name]; !ok || lvl > old.Level {
			p.Skills[name] = profile.Skill{Level: lvl, Years: yrs}
		}
	}
	if len(p.Skills) == 0 && errs["skills"] == "" {
		errs["skills"] = "Informe ao menos uma skill com nível 1 ou mais."
	}
	p.Companies.Favorite = splitList(f.Favorite)
	p.Companies.Blocked = splitList(f.Blocked)
	for _, sk := range splitList(f.Avoid) {
		if c := canonicalSkill(sk); !slices.Contains(p.AvoidSkills, c) {
			p.AvoidSkills = append(p.AvoidSkills, c)
		}
	}
	slices.Sort(p.AvoidSkills)

	if len(errs) == 0 {
		if err := p.Validate(); err != nil {
			errs["form"] = err.Error()
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return p, nil
}

func weightValue(raw string, opts []weightOption) (float64, bool) {
	for _, o := range opts {
		if o.Value == raw {
			v, _ := strconv.ParseFloat(raw, 64)
			return v, true
		}
	}
	return 0, false
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.ToLower(strings.TrimSpace(part)); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
