package web

import (
	"context"
	"errors"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/rounds"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// The startups page: companies that raised a recent round, with the
// contacts their sites publish and an email draft to write to them.

var leadLabels = map[string]string{
	model.LeadNew:       "novas",
	model.LeadContacted: "contatadas",
	model.LeadReplied:   "responderam",
	model.LeadDiscarded: "descartadas",
}

// leadLabel names one startup's state, singular.
func leadLabel(st string) string {
	switch st {
	case model.LeadContacted:
		return "contatada"
	case model.LeadReplied:
		return "respondeu"
	case model.LeadDiscarded:
		return "descartada"
	}
	return "nova"
}

var contactLabels = map[string]string{
	model.ContactHiring:  "vagas/RH",
	model.ContactPerson:  "pessoa",
	model.ContactGeneral: "geral",
}

type emailView struct {
	model.Contact
	Label  string
	MailTo template.URL
}

type startupViewData struct {
	model.Startup
	StageLabel string
	Emails     []emailView
	Subject    string
	Draft      string
	SearchCEO  string
	SearchRec  string
	InRegistry bool // its job board is collected into the feed
}

type statusTab struct {
	Value, Label string
	N            int
	Active       bool
}

type startupsPage struct {
	base
	Startups  []startupViewData
	Tabs      []statusTab
	Status    string
	Abroad    bool // showing startups outside Brazil too
	Hidden    int  // abroad startups hidden by the filter
	CanCheck  bool
	Total     int
	Unchecked int
}

var startupFlashes = map[string]string{
	"lead":     "Situação atualizada.",
	"notes":    "Notas salvas.",
	"domain":   "Site salvo. Os contatos estão sendo lidos de novo: recarregue a página em alguns segundos.",
	"checking": "Lendo o site de novo: recarregue a página em alguns segundos.",
}

func (s *server) handleStartups(w http.ResponseWriter, r *http.Request) {
	all, err := s.d.Store.ListStartups()
	if err != nil {
		s.serverError(w, err)
		return
	}
	q := r.URL.Query()
	status := q.Get("status")
	if status != "" && !slices.Contains(model.LeadStates, status) {
		status = ""
	}
	abroad := q.Get("abroad") == "1"
	p := startupsPage{base: s.base("Startups", "startups"), Status: status, Abroad: abroad, CanCheck: s.d.CheckStartup != nil}
	if f, ok := startupFlashes[q.Get("ok")]; ok {
		p.Flash = f
	}
	counts := map[string]int{}
	prof := s.profile()
	for _, st := range all {
		if !abroad && !st.Brazil {
			if st.Status == status || (status == "" && st.Status != model.LeadDiscarded) {
				p.Hidden++
			}
			continue
		}
		counts[st.Status]++
		p.Total++
		if st.CheckedAt.IsZero() {
			p.Unchecked++
		}
		if status == "" && st.Status == model.LeadDiscarded || status != "" && st.Status != status {
			continue
		}
		p.Startups = append(p.Startups, startupView(st, prof))
	}
	p.Tabs = append(p.Tabs, statusTab{Value: "", Label: "abertas", N: p.Total - counts[model.LeadDiscarded], Active: status == ""})
	for _, st := range model.LeadStates {
		p.Tabs = append(p.Tabs, statusTab{Value: st, Label: leadLabels[st], N: counts[st], Active: status == st})
	}
	s.render(w, http.StatusOK, "startups", p)
}

func startupView(st model.Startup, p *profile.Profile) startupViewData {
	v := startupViewData{Startup: st, StageLabel: rounds.StageLabel(st.Stage)}
	v.Subject, v.Draft = rounds.Draft(st, p)
	for _, e := range st.Emails {
		v.Emails = append(v.Emails, emailView{Contact: e, Label: contactLabels[e.Kind],
			MailTo: template.URL(rounds.MailTo(e.Email, v.Subject, v.Draft))})
	}
	v.SearchCEO = rounds.LinkedInSearch(st.Name, "CEO founder")
	v.SearchRec = rounds.LinkedInSearch(st.Name, "tech recruiter")
	v.InRegistry = st.ATS == "greenhouse" || st.ATS == "lever" || st.ATS == "ashby"
	return v
}

// startupsBack keeps the list's filters after a POST.
func startupsBack(r *http.Request) string {
	return safeBack(r.PostForm.Get("back"), "/startups")
}

func (s *server) startupFromPath(w http.ResponseWriter, r *http.Request) (model.Startup, bool) {
	st, err := s.d.Store.GetStartup(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, http.StatusNotFound, "Startup não encontrada.")
		return st, false
	}
	if err != nil {
		s.serverError(w, err)
		return st, false
	}
	return st, true
}

func (s *server) handleStartupStatus(w http.ResponseWriter, r *http.Request) {
	st, ok := s.startupFromPath(w, r)
	if !ok {
		return
	}
	to := r.PostForm.Get("to")
	if !slices.Contains(model.LeadStates, to) {
		s.renderError(w, http.StatusUnprocessableEntity, "Situação inválida.")
		return
	}
	if to == model.LeadContacted && st.ContactedAt.IsZero() {
		st.ContactedAt = s.now()
	}
	st.Status = to
	if err := s.d.Store.PutStartup(st); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, withFlash(startupsBack(r), "lead"))
}

func (s *server) handleStartupNotes(w http.ResponseWriter, r *http.Request) {
	st, ok := s.startupFromPath(w, r)
	if !ok {
		return
	}
	notes := strings.TrimSpace(r.PostForm.Get("notes"))
	if len(notes) > 4000 {
		s.renderError(w, http.StatusUnprocessableEntity, "Notas longas demais (máximo 4000 caracteres).")
		return
	}
	st.Notes = notes
	if err := s.d.Store.PutStartup(st); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, withFlash(startupsBack(r), "notes"))
}

var reDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// cleanDomain accepts "vereda.com.br", "https://www.vereda.com.br/sobre".
func cleanDomain(raw string) (string, bool) {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	d, _, _ = strings.Cut(d, "/")
	d = strings.TrimPrefix(d, "www.")
	return d, len(d) <= 253 && reDomain.MatchString(d)
}

func (s *server) handleStartupDomain(w http.ResponseWriter, r *http.Request) {
	st, ok := s.startupFromPath(w, r)
	if !ok {
		return
	}
	d, valid := cleanDomain(r.PostForm.Get("domain"))
	if !valid {
		s.renderError(w, http.StatusUnprocessableEntity, "Site inválido. Escreva só o domínio, por exemplo vereda.com.br.")
		return
	}
	if d != st.Domain {
		st.Emails, st.CareersURL, st.LinkedIn, st.ATS, st.ATSSlug = nil, "", "", "", ""
		st.CheckedAt = time.Time{}
	}
	st.Domain, st.DomainSure = d, true
	if err := s.d.Store.PutStartup(st); err != nil {
		s.serverError(w, err)
		return
	}
	s.checkInBackground(st.ID)
	redirect(w, r, withFlash(startupsBack(r), "domain"))
}

func (s *server) handleStartupCheck(w http.ResponseWriter, r *http.Request) {
	st, ok := s.startupFromPath(w, r)
	if !ok {
		return
	}
	if s.d.CheckStartup == nil {
		s.renderError(w, http.StatusServiceUnavailable, "Este servidor não lê sites. Rode cockpit collect rounds.")
		return
	}
	s.checkInBackground(st.ID)
	redirect(w, r, withFlash(startupsBack(r), "checking"))
}

// checkInBackground reads a startup's site without holding the request:
// guessing a domain can take a minute.
func (s *server) checkInBackground(id string) {
	if s.d.CheckStartup == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if err := s.d.CheckStartup(ctx, id); err != nil {
			log.Printf("web: check startup %s: %v", id, err)
		}
	}()
}
