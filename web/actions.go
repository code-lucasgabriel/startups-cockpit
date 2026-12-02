package web

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
)

// reachedApplied reports whether the application was ever applied, which
// is when interview rounds can happen.
func reachedApplied(app model.Application) bool {
	switch app.State {
	case model.StateApplied, model.StateScreening, model.StateInterviewing, model.StateOffer,
		model.StateAccepted, model.StateRejected, model.StateDeclined, model.StateWithdrawn:
		return true
	}
	return false
}

// coverLetter renders the cover letter form's result. The form is a GET
// (rendering changes nothing), so the letter can be re-rendered freely.
func (s *server) coverLetter(r *http.Request, job model.Job, p *jobPage) {
	for name := range pipeline.DefaultCoverLetters {
		p.CoverTemplates = append(p.CoverTemplates, name)
	}
	sort.Strings(p.CoverTemplates)
	q := r.URL.Query()
	p.CoverTmpl = q.Get("cover")
	p.CoverWhy = strings.TrimSpace(q.Get("why"))
	if p.CoverTmpl == "" {
		p.CoverTmpl = "short"
		return
	}
	tmpl, ok := pipeline.DefaultCoverLetters[p.CoverTmpl]
	switch {
	case !ok:
		p.CoverErr = "Modelo de carta desconhecido."
		return
	case p.CoverWhy == "":
		p.CoverErr = "Escreva por que esta empresa: é o trecho que torna a carta sua."
		return
	case len(p.CoverWhy) > maxWhyLen:
		p.CoverErr = fmt.Sprintf("O motivo deve ter no máximo %d caracteres.", maxWhyLen)
		return
	}
	letter, err := pipeline.RenderCoverLetter(tmpl, pipeline.CoverVars{
		Company:    job.Company,
		Role:       job.Title,
		TopSkills:  pipeline.TopSkills(job, s.profile(), coverTopSkills),
		WhyCompany: p.CoverWhy,
	})
	if err != nil {
		p.CoverErr = "Não foi possível montar a carta: " + err.Error()
		return
	}
	p.Cover = letter
}

// handleState moves the job's application to another state. Jobs without an
// application start in new.
func (s *server) handleState(w http.ResponseWriter, r *http.Request) {
	job, ok := s.findJob(w, r)
	if !ok {
		return
	}
	to := strings.TrimSpace(r.PostForm.Get("to"))
	note := strings.TrimSpace(r.PostForm.Get("note"))
	// A dismissal may say why; the reason is what the profile learns from.
	reason := strings.TrimSpace(r.PostForm.Get("reason"))
	fail := func(msg string) {
		s.renderJob(w, r, job, http.StatusUnprocessableEntity, formErrs{state: msg, note: note})
	}
	if len(note) > maxNoteLen {
		fail(fmt.Sprintf("A nota deve ter no máximo %d caracteres.", maxNoteLen))
		return
	}
	if reason != "" && (to != model.StateDismissed || !model.IsDismissReason(reason)) {
		fail("Motivo de descarte inválido.")
		return
	}
	app, _, err := s.application(job.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	from := app.State
	if !pipeline.IsKnown(to) {
		fail(fmt.Sprintf("Estado desconhecido: %q.", to))
		return
	}
	histNote := note
	if reason != "" && histNote == "" {
		histNote = "motivo: " + reasonLabel(reason)
	}
	if err := pipeline.Transition(&app, to, s.now(), histNote); err != nil {
		fail(fmt.Sprintf("Transição inválida: %s → %s.", stateLabel(from), stateLabel(to)))
		return
	}
	if err := s.d.Store.SaveApplication(app, s.now()); err != nil {
		s.serverError(w, err)
		return
	}
	if reason == "" {
		redirect(w, r, safeBack(r.PostForm.Get("back"), jobPath(job.ID)+"?ok=state"))
		return
	}
	flash, err := s.recordDismissal(job, reason)
	if err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, withFlash(safeBack(r.PostForm.Get("back"), jobPath(job.ID)), flash))
}

// handleInterview records which loop tracks were asked in an interview
// round. The log feeds the company's loop weights, so readiness for every
// job of that company moves.
func (s *server) handleInterview(w http.ResponseWriter, r *http.Request) {
	job, ok := s.findJob(w, r)
	if !ok {
		return
	}
	fail := func(msg string) {
		s.renderJob(w, r, job, http.StatusUnprocessableEntity, formErrs{interview: msg})
	}
	asked := r.PostForm["track"]
	if len(asked) == 0 {
		fail("Marque pelo menos uma trilha cobrada na entrevista.")
		return
	}
	for _, t := range asked {
		if !slices.Contains(model.LoopTracks, t) {
			fail(fmt.Sprintf("Trilha desconhecida: %q.", t))
			return
		}
	}
	app, has, err := s.application(job.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !has || !reachedApplied(app) {
		fail("Mova a vaga para \"Aplicada\" antes de registrar entrevistas.")
		return
	}
	if err := pipeline.RecordInterview(&app, asked...); err != nil {
		fail(err.Error())
		return
	}
	if err := s.d.Store.SaveApplication(app, s.now()); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, jobPath(job.ID)+"?ok=interview")
}

// handleNotes replaces the application's notes. A job without an
// application gets one in state new.
func (s *server) handleNotes(w http.ResponseWriter, r *http.Request) {
	job, ok := s.findJob(w, r)
	if !ok {
		return
	}
	notes := strings.TrimSpace(r.PostForm.Get("notes"))
	if len(notes) > maxNotesLen {
		s.renderJob(w, r, job, http.StatusUnprocessableEntity, formErrs{
			notes:      fmt.Sprintf("As notas devem ter no máximo %d caracteres.", maxNotesLen),
			notesDraft: &notes,
		})
		return
	}
	app, _, err := s.application(job.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	app.Notes = notes
	if err := s.d.Store.SaveApplication(app, s.now()); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, jobPath(job.ID)+"?ok=notes")
}
