package web

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// Dismissing with a reason, and the profile page panel that shows what the
// reasons taught: suggestions to apply or ignore, and muted companies.

// reasonLabels name the dismissal reasons as the buttons show them.
var reasonLabels = map[string]string{
	model.ReasonArea:      "não é minha área",
	model.ReasonTooSenior: "sênior demais",
	model.ReasonTooJunior: "júnior demais",
	model.ReasonCompany:   "empresa não me interessa",
	model.ReasonStack:     "stack que não quero",
	model.ReasonSalary:    "salário baixo",
	model.ReasonLocation:  "local/fuso",
	model.ReasonOther:     "outro",
}

func reasonLabel(r string) string {
	if l, ok := reasonLabels[r]; ok {
		return l
	}
	return r
}

type reasonOpt struct{ Value, Label string }

// dismissForm is the data of the "dismiss" template: a disclosure whose
// buttons each dismiss the job with one reason.
type dismissForm struct {
	Action, CSRF, Back string
	Reasons            []reasonOpt
}

func newDismissForm(jobID, csrf, back string) dismissForm {
	f := dismissForm{Action: jobPath(jobID) + "/state", CSRF: csrf, Back: back}
	for _, r := range model.DismissReasons {
		f.Reasons = append(f.Reasons, reasonOpt{r, reasonLabels[r]})
	}
	return f
}

// withFlash adds ?ok=key to a local path.
func withFlash(path, key string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	q.Set("ok", key)
	u.RawQuery = q.Encode()
	return u.String()
}

// recordDismissal stores why job was dismissed and, for "empresa não me
// interessa", mutes its company at once. It returns the flash key to show.
func (s *server) recordDismissal(job model.Job, reason string) (string, error) {
	job = withFamily(job)
	skills := job.SkillsRequired
	if len(skills) == 0 {
		skills = job.SkillsNice
	}
	d := model.Dismissal{
		JobID: job.ID, Reason: reason, CompanyID: job.CompanyID, Company: job.Company,
		Family: job.Family, Seniority: job.Seniority, Skills: skills, At: s.now(),
	}
	if err := s.d.Store.SaveDismissal(d); err != nil {
		return "", err
	}
	if reason != model.ReasonCompany {
		return "dismissed", nil
	}
	key := store.CompanyKey(job)
	if key == "" {
		return "dismissed", nil
	}
	name := strings.TrimSpace(job.Company)
	if name == "" {
		name = job.CompanyID
	}
	if err := s.d.Store.MuteCompany(model.MutedCompany{Key: key, Name: name, JobID: job.ID, At: s.now()}); err != nil {
		return "", err
	}
	return "muted", nil
}

// learnPanel is "Aprendido com seus descartes" on the profile page.
type learnPanel struct {
	Dismissals  int
	ByReason    []reasonCount
	Suggestions []suggestionView
	Muted       []model.MutedCompany
	Err         string
}

type reasonCount struct {
	Label string
	N     int
}

type suggestionView struct {
	ID, Text, Why string
}

// learnPanel loads the dismissals and turns them into the panel.
func (s *server) learnPanel(p *profile.Profile) (learnPanel, error) {
	var lp learnPanel
	ds, err := s.d.Store.ListDismissals()
	if err != nil {
		return lp, err
	}
	ignored, err := s.d.Store.IgnoredSuggestions()
	if err != nil {
		return lp, err
	}
	if lp.Muted, err = s.d.Store.ListMutedCompanies(); err != nil {
		return lp, err
	}
	lp.Dismissals = len(ds)
	counts := map[string]int{}
	for _, d := range ds {
		counts[d.Reason]++
	}
	for _, r := range model.DismissReasons {
		if counts[r] > 0 {
			lp.ByReason = append(lp.ByReason, reasonCount{reasonLabel(r), counts[r]})
		}
	}
	for _, sg := range pipeline.Suggest(ds, p, ignored) {
		lp.Suggestions = append(lp.Suggestions, describeSuggestion(sg))
	}
	return lp, nil
}

// familyWeightLabel names a family weight as the profile form does.
func familyWeightLabel(w float64) string {
	return weightLabel(fmtWeight(w, familyOptions), familyOptions)
}

func weightLabel(v string, opts []weightOption) string {
	for _, o := range opts {
		if o.Value == v {
			return o.Label
		}
	}
	return v
}

// descartadas counts dismissed jobs: "1 vaga descartada", "3 vagas descartadas".
func descartadas(n int) string {
	if n == 1 {
		return "1 vaga descartada"
	}
	return fmt.Sprintf("%d vagas descartadas", n)
}

func describeSuggestion(sg pipeline.Suggestion) suggestionView {
	v := suggestionView{ID: sg.ID}
	switch sg.Kind {
	case pipeline.SuggestFamily:
		v.Text = fmt.Sprintf("Mudar a área %s de \"%s\" para \"%s\"", sg.Family,
			familyWeightLabel(sg.From), familyWeightLabel(sg.To))
		v.Why = fmt.Sprintf("%s na área %s como \"%s\".", descartadas(sg.Count), sg.Family, reasonLabel(sg.Reason))
		if sg.To <= 0 {
			v.Why += " Vagas dessa área saem do feed."
		}
	case pipeline.SuggestSeniority:
		v.Text = fmt.Sprintf("Deixar de aceitar vagas %s", seniorityLabel(sg.Seniority))
		v.Why = fmt.Sprintf("%s de nível %s como \"%s\". Vagas desse nível saem do feed.",
			descartadas(sg.Count), seniorityLabel(sg.Seniority), reasonLabel(sg.Reason))
	case pipeline.SuggestAvoid:
		v.Text = fmt.Sprintf("Evitar a skill %s", sg.Skill)
		v.Why = fmt.Sprintf("Pedida em %s como \"%s\". Vagas que pedem %s perdem fit; nenhuma sai do feed.",
			descartadas(sg.Count), reasonLabel(sg.Reason), sg.Skill)
	}
	return v
}

// renderLearnError re-renders the profile page with a panel error (422).
func (s *server) renderLearnError(w http.ResponseWriter, msg string) {
	p := s.profile()
	page := s.setupPage(formFromProfile(p))
	page.Learn.Err = msg
	s.render(w, http.StatusUnprocessableEntity, "setup", page)
}

// handleApplySuggestion applies one suggestion to profile.yaml through the
// same save path as the profile form, then rescores.
func (s *server) handleApplySuggestion(w http.ResponseWriter, r *http.Request) {
	id := r.PostForm.Get("id")
	if s.d.ProfilePath == "" {
		s.renderLearnError(w, "Este servidor não tem um profile.yaml para gravar.")
		return
	}
	ds, err := s.d.Store.ListDismissals()
	if err != nil {
		s.serverError(w, err)
		return
	}
	cur := s.profile()
	var sg *pipeline.Suggestion
	for _, x := range pipeline.Suggest(ds, cur, nil) {
		if x.ID == id {
			sg = &x
			break
		}
	}
	if sg == nil {
		s.renderLearnError(w, "Essa sugestão não vale mais para o seu perfil.")
		return
	}
	np, err := pipeline.Apply(cur, *sg)
	if errors.Is(err, pipeline.ErrStaleSuggestion) {
		s.renderLearnError(w, "Essa sugestão não vale mais para o seu perfil.")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	if err := s.saveProfile(np); err != nil {
		s.renderLearnError(w, err.Error())
		return
	}
	if s.d.OnProfileSaved != nil {
		if err := s.d.OnProfileSaved(np); err != nil {
			s.serverError(w, fmt.Errorf("perfil salvo, mas o recálculo dos scores falhou: %w", err))
			return
		}
	}
	redirect(w, r, "/setup?ok=learned#aprendido")
}

// saveProfile writes p to profile.yaml and makes it the current profile.
func (s *server) saveProfile(p *profile.Profile) error {
	if err := profile.Save(s.d.ProfilePath, p); err != nil {
		return err
	}
	s.setProfile(p)
	return nil
}

// handleIgnoreSuggestion hides a suggestion for good.
func (s *server) handleIgnoreSuggestion(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PostForm.Get("id"))
	if id == "" || len(id) > 200 {
		s.renderLearnError(w, "Sugestão inválida.")
		return
	}
	if err := s.d.Store.IgnoreSuggestion(id, s.now()); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, "/setup?ok=ignored#aprendido")
}

// handleUnmute undoes a company mute: its jobs come back to the feed.
func (s *server) handleUnmute(w http.ResponseWriter, r *http.Request) {
	ok, err := s.d.Store.UnmuteCompany(r.PostForm.Get("key"))
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !ok {
		s.renderLearnError(w, "Essa empresa não está silenciada.")
		return
	}
	redirect(w, r, "/setup?ok=unmuted#aprendido")
}

// loadLearn fills the setup page's panel, logging instead of failing the
// page: the profile form must stay usable.
func (s *server) loadLearn(p *profile.Profile) learnPanel {
	lp, err := s.learnPanel(p)
	if err != nil {
		log.Printf("web: learn panel: %v", err)
		lp.Err = "Não foi possível ler os descartes. Veja o log do servidor."
	}
	return lp
}
