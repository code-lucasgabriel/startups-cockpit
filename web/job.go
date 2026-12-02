package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
)

// Limits of free-text fields.
const (
	maxNoteLen  = 2000
	maxNotesLen = 20000
	maxWhyLen   = 2000
)

// coverTopSkills is how many skills the cover letter names.
const coverTopSkills = 3

// flashes are the success messages a redirect can ask for. Only these keys
// are accepted, so the query string cannot inject arbitrary text.
var flashes = map[string]string{
	"state":     "Estado atualizado.",
	"interview": "Entrevista registrada. Os pesos da empresa foram recalculados.",
	"notes":     "Notas salvas.",
	"profile":   "Perfil salvo. As vagas foram pontuadas de novo com ele.",
	"dismissed": "Vaga descartada. O motivo fica registrado e vira sugestões na página Perfil.",
	"muted":     "Vaga descartada e empresa silenciada: as vagas dela saem do feed. Para desfazer, vá em Perfil.",
	"learned":   "Sugestão aplicada ao perfil. As vagas foram pontuadas de novo.",
	"ignored":   "Sugestão ignorada. Ela não volta a aparecer.",
	"unmuted":   "Empresa de volta ao feed.",
}

type loopRow struct {
	Track        string
	Weight       float64
	Progress     float64
	Contribution float64 // weight × progress, 0-1
	Gap          bool
}

type interviewCount struct {
	Track string
	N     int
}

type jobPage struct {
	base
	Job      model.Job
	Score    model.Score
	ScoredAt time.Time
	Live     bool // score computed now because none was stored

	Readiness   int
	Decision    string
	GapSentence string
	Loop        []loopRow
	Company     bool // loop weights come from this company's interview log
	LoopTracks  []string

	HasApp     bool
	App        model.Application
	State      string
	Next       []string // next states, except dismissed, which has its own form
	CanDismiss bool
	Dismiss    dismissForm
	Interviews []interviewCount
	CanLog     bool // the application reached applied, so interviews can be logged

	Band    pipeline.Band
	HasBand bool

	Kit            string
	CoverTemplates []string
	CoverTmpl      string
	CoverWhy       string
	Cover          string
	CoverErr       string

	StateErr     string
	InterviewErr string
	NotesErr     string
	NoteDraft    string
	NotesDraft   string
}

// formErrs carries inline errors and the user's input back to the page.
type formErrs struct {
	state, interview, notes string
	note                    string  // transition note typed by the user
	notesDraft              *string // notes typed by the user, on error
}

func (s *server) handleJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.findJob(w, r)
	if !ok {
		return
	}
	s.renderJob(w, r, job, http.StatusOK, formErrs{})
}

// findJob loads the job named in the path, answering 404 when it does not
// exist.
func (s *server) findJob(w http.ResponseWriter, r *http.Request) (model.Job, bool) {
	job, err := s.d.Store.GetJob(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, http.StatusNotFound, "Vaga não encontrada.")
		return job, false
	}
	if err != nil {
		s.serverError(w, err)
		return job, false
	}
	return job, true
}

// application returns the job's application, or a fresh one in state new.
func (s *server) application(jobID string) (model.Application, bool, error) {
	app, err := s.d.Store.GetApplication(jobID)
	if errors.Is(err, store.ErrNotFound) {
		return pipeline.NewApplication(jobID, s.now()), false, nil
	}
	return app, err == nil, err
}

func (s *server) renderJob(w http.ResponseWriter, r *http.Request, job model.Job, status int, fe formErrs) {
	p := jobPage{
		base:         s.base(job.Title, "feed"),
		Job:          withFamily(job),
		LoopTracks:   model.LoopTracks,
		StateErr:     fe.state,
		InterviewErr: fe.interview,
		NotesErr:     fe.notes,
		NoteDraft:    fe.note,
	}
	p.Flash = flashes[r.URL.Query().Get("ok")]

	sc, at, err := s.d.Store.GetScore(job.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		sc = score.Fit(job, s.profile(), s.d.Config)
		p.Live = true
	case err != nil:
		s.serverError(w, err)
		return
	}
	p.Score, p.ScoredAt = sc, at

	lv, err := s.loadLive()
	if err != nil {
		s.serverError(w, err)
		return
	}
	var gap string
	p.Readiness, gap, p.Decision = lv.readiness(job, sc)
	company := lv.companyWeights(job)
	p.Company = len(company) > 0
	weights := score.LoopWeights(job, company)
	for _, t := range model.LoopTracks {
		pr := clamp01(lv.progress[t])
		p.Loop = append(p.Loop, loopRow{Track: t, Weight: weights[t], Progress: pr, Contribution: weights[t] * pr, Gap: t == gap})
	}
	if gap != "" {
		// Readiness is advice for the interview; it never changes the decision.
		p.GapSentence = fmt.Sprintf("Antes da entrevista, estude %s: é sua maior lacuna para esta vaga (%s do loop).",
			strings.ToLower(s.trackName(gap)), fmtPct(weights[gap]))
	} else {
		p.GapSentence = "Você está com todas as trilhas do loop completas para esta vaga."
	}

	app, has, err := s.application(job.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	p.HasApp, p.App, p.State = has, app, app.State
	for _, st := range pipeline.NextStates(app.State) {
		if st == model.StateDismissed {
			p.CanDismiss = true
			continue
		}
		p.Next = append(p.Next, st)
	}
	p.Dismiss = newDismissForm(job.ID, s.token, "")
	p.CanLog = reachedApplied(app)
	counts := map[string]int{}
	for _, t := range app.InterviewLog {
		counts[t]++
	}
	for _, t := range model.LoopTracks {
		if counts[t] > 0 {
			p.Interviews = append(p.Interviews, interviewCount{Track: t, N: counts[t]})
		}
	}
	p.NotesDraft = app.Notes
	if fe.notesDraft != nil {
		p.NotesDraft = *fe.notesDraft
	}

	jobs, err := s.d.Store.ListJobs(store.JobFilter{IncludeGone: true})
	if err != nil {
		s.serverError(w, err)
		return
	}
	p.Band, p.HasBand = pipeline.BandFor(pipeline.Bands(jobs), job.Family, job.Seniority)

	prof := s.profile()
	p.Kit = pipeline.ApplicationKit(job, prof, prof.Links)
	s.coverLetter(r, job, &p)
	s.render(w, status, "job", p)
}
