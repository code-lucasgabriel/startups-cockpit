// Package web serves the cockpit's local web UI: feed, job detail, tracks
// and pipeline. It is server-rendered with html/template and has no external
// assets, so it works offline.
//
// Every action is a plain HTML form. Mutations are POSTs answered with a
// redirect (POST-redirect-GET); invalid input re-renders the page with the
// error inline and status 422. POSTs are protected against cross-site
// requests twice: the standard library's cross-origin check (Sec-Fetch-Site
// / Origin against Host) and a per-process token in a hidden form field.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/cv"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/practice"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

// Deps is everything the UI needs. The CLI's `serve` command builds it.
type Deps struct {
	Store   *store.Store
	Profile *profile.Profile
	Config  profile.Config
	Tracks  map[string]*tracks.Track
	Now     func() time.Time // nil means time.Now
	// AllowedHosts, when set, is the list of host names (without port) the UI
	// answers to; any other Host header gets 421. Set it when serving on
	// loopback so a DNS-rebinding page cannot reach the UI.
	AllowedHosts []string

	// ProfilePath is the profile.yaml the setup page writes. Empty disables
	// saving and the first-run redirect to /setup.
	ProfilePath string
	// DataDir, when set, is where a private copy of the uploaded CV is kept.
	DataDir string
	// OnProfileSaved runs after the setup page saves a new profile, e.g. to
	// rescore the jobs with it.
	OnProfileSaved func(*profile.Profile) error
	// CheckStartup, when set, reads a startup's site again and stores the
	// contacts found. The startups page calls it in the background.
	CheckStartup func(ctx context.Context, id string) error
	// Collect, when set, runs every enabled source and rescores. The status
	// strip's button calls it in the background, one collection at a time.
	Collect func(ctx context.Context) error
	// SyncPractice, when set, reads the connected practice accounts and
	// rescores. Saving an account calls it in the background.
	SyncPractice func(ctx context.Context) error
	// PracticeDue, with Background and SyncPractice, keeps the practice
	// accounts in sync while the server runs: it is checked every minute
	// and, when it says so, SyncPractice runs in the background unless a
	// collection is already running. The loop ends with Background.
	PracticeDue func() (bool, error)
	// SearchPrompt, when set, returns a message to paste into Claude Code
	// so it finds companies the sources miss and adds them to the cockpit.
	// The feed shows it.
	SearchPrompt func() string
	Background   context.Context
}

// maxFormBytes caps the body of every POST.
const maxFormBytes = 1 << 20

// maxUploadBytes caps a multipart POST (the CV upload), with room for the
// other fields.
const maxUploadBytes = cv.MaxBytes + maxFormBytes

// csrfField is the name of the hidden form field holding the token.
const csrfField = "csrf"

// contentSecurityPolicy allows nothing external: the page uses only its own
// stylesheet, no scripts, no frames, and forms post back to itself.
const contentSecurityPolicy = "default-src 'none'; style-src 'self'; img-src 'self'; " +
	"form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

type server struct {
	d     Deps
	mu    sync.RWMutex // guards d.Profile, which the setup page replaces
	pages map[string]*template.Template
	token string
	cop   *http.CrossOriginProtection

	collecting atomic.Bool // a collection started here is running
}

// New returns the UI's HTTP handler. Store is required. A nil Profile is an
// empty profile, nil Tracks are the embedded tracks, a Config without FX
// rates or weights gets the defaults, and a nil Now is time.Now.
func New(d Deps) (http.Handler, error) {
	if d.Store == nil {
		return nil, errors.New("web: Deps.Store is required")
	}
	if d.Profile == nil {
		d.Profile = &profile.Profile{}
	}
	if d.Tracks == nil {
		t, err := tracks.Load()
		if err != nil {
			return nil, fmt.Errorf("web: load tracks: %w", err)
		}
		d.Tracks = t
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	def := profile.DefaultConfig()
	if len(d.Config.FX) == 0 {
		d.Config.FX = def.FX
	}
	if d.Config.Weights == (profile.Weights{}) {
		d.Config.Weights = def.Weights
	}

	tok := make([]byte, 32)
	if _, err := rand.Read(tok); err != nil {
		return nil, fmt.Errorf("web: csrf token: %w", err)
	}
	s := &server{d: d, token: hex.EncodeToString(tok), cop: http.NewCrossOriginProtection()}
	if d.Background != nil && d.PracticeDue != nil && d.SyncPractice != nil {
		go s.practiceLoop(d.Background, practiceCheckEvery)
	}
	if err := s.parseTemplates(); err != nil {
		return nil, err
	}

	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", s.handleFeed)
	mux.HandleFunc("GET /jobs/{id}", s.handleJob)
	mux.HandleFunc("POST /jobs/{id}/state", s.handleState)
	mux.HandleFunc("POST /jobs/{id}/interview", s.handleInterview)
	mux.HandleFunc("POST /jobs/{id}/notes", s.handleNotes)
	mux.HandleFunc("GET /tracks", s.handleTracks)
	mux.HandleFunc("GET /pipeline", s.handlePipeline)
	mux.HandleFunc("GET /close", s.handleClose)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /setup", s.handleSetup)
	mux.HandleFunc("POST /setup/cv", s.handleSetupCV)
	mux.HandleFunc("POST /setup", s.handleSaveProfile)
	mux.HandleFunc("POST /setup/learn/apply", s.handleApplySuggestion)
	mux.HandleFunc("POST /setup/learn/ignore", s.handleIgnoreSuggestion)
	mux.HandleFunc("POST /setup/learn/unmute", s.handleUnmute)
	mux.HandleFunc("GET /startups", s.handleStartups)
	mux.HandleFunc("POST /startups/{id}/status", s.handleStartupStatus)
	mux.HandleFunc("POST /startups/{id}/notes", s.handleStartupNotes)
	mux.HandleFunc("POST /startups/{id}/domain", s.handleStartupDomain)
	mux.HandleFunc("POST /startups/{id}/check", s.handleStartupCheck)
	mux.HandleFunc("POST /collect", s.handleCollect)
	mux.HandleFunc("POST /practice/sync", s.handleSyncPractice)
	mux.HandleFunc("POST /practice/{platform}", s.handleSaveAccount)
	mux.HandleFunc("POST /practice/{platform}/delete", s.handleDeleteAccount)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.renderError(w, http.StatusNotFound, "Página não encontrada.")
	})
	return s.secure(mux), nil
}

func (s *server) now() time.Time { return s.d.Now() }

// profile returns the current profile; the setup page may replace it.
func (s *server) profile() *profile.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.Profile
}

func (s *server) setProfile(p *profile.Profile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Profile = p
}

// needsSetup reports whether the first-run setup should be shown: there is a
// profile file to write and the profile is still empty or the example.
func (s *server) needsSetup() bool {
	return s.d.ProfilePath != "" && s.profile().NeedsOnboarding()
}

// secure sets the security headers on every response and guards POSTs
// against cross-site requests.
func (s *server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			http.Error(w, "host não permitido", http.StatusMisdirectedRequest)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		h.Set("Cache-Control", "no-store")
		if err := s.cop.Check(r); err != nil {
			s.renderError(w, http.StatusForbidden, "Requisição de outra origem recusada.")
			return
		}
		var err error
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
			err = r.ParseMultipartForm(maxFormBytes)
		} else {
			r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
			err = r.ParseForm()
		}
		if err != nil {
			s.renderError(w, http.StatusBadRequest, "Formulário inválido.")
			return
		}
		got := r.PostForm.Get(csrfField)
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			s.renderError(w, http.StatusForbidden, "Token do formulário inválido ou expirado. Recarregue a página e tente de novo.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// base is embedded in every page's data.
type base struct {
	Title string
	Nav   string // active menu entry
	CSRF  string
	Flash string // success message after a redirect
	HUD   hud    // status strip shown on every page
	Setup bool   // the profile still needs the first-run setup
	// Refresh, when positive, reloads the page after that many seconds. The
	// feed and the sources page set it while a collection runs, so they show
	// its result without a script; pages with forms never do, so nothing
	// being typed is lost.
	Refresh int
}

func (s *server) base(title, nav string) base {
	b := base{Title: title, Nav: nav, CSRF: s.token, HUD: s.hud(), Setup: s.needsSetup()}
	if b.HUD.Collect.Running && (nav == "feed" || nav == "health") {
		b.Refresh = refreshEvery
	}
	return b
}

func (s *server) parseTemplates() error {
	funcs := s.funcs()
	entries, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return err
	}
	s.pages = map[string]*template.Template{}
	for _, e := range entries {
		name := strings.TrimPrefix(e, "templates/")
		if name == "layout.html" {
			continue
		}
		t, err := template.New(name).Funcs(funcs).ParseFS(templateFS, "templates/layout.html", e)
		if err != nil {
			return fmt.Errorf("web: parse %s: %w", name, err)
		}
		s.pages[strings.TrimSuffix(name, ".html")] = t
	}
	return nil
}

// render executes a page into a buffer first, so a template error becomes a
// clean 500 instead of a half-written page.
func (s *server) render(w http.ResponseWriter, status int, page string, data any) {
	t, ok := s.pages[page]
	if !ok {
		http.Error(w, "template not found: "+page, http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		log.Printf("web: render %s: %v", page, err)
		http.Error(w, "erro ao montar a página", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

type errorPage struct {
	base
	Status  int
	Message string
}

func (s *server) renderError(w http.ResponseWriter, status int, msg string) {
	s.render(w, status, "error", errorPage{base: s.base(http.StatusText(status), ""), Status: status, Message: msg})
}

func (s *server) serverError(w http.ResponseWriter, err error) {
	log.Printf("web: %v", err)
	s.renderError(w, http.StatusInternalServerError, "Erro interno. Veja o log do servidor.")
}

// redirect answers a successful POST with 303 See Other.
func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// safeBack returns back when it is a local path (so a form cannot redirect
// to another site), otherwise def.
func safeBack(back, def string) string {
	if back == "" || !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.HasPrefix(back, "/\\") {
		return def
	}
	u, err := url.Parse(back)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return def
	}
	return back
}

// jobPath is the URL of a job's detail page. Ids may hold "/" and "#"
// (e.g. GitHub issues), so they are path-escaped.
func jobPath(id string) string { return "/jobs/" + url.PathEscape(id) }

// live is the state that moves as the user practices and interviews:
// evidence, track progress and per-company loop weights. Readiness is
// always computed from it, never only read from the stored score.
type live struct {
	evidence []model.Evidence
	apps     []model.Application
	progress map[string]float64
	company  map[string]map[string]float64

	thresholds profile.DecisionThresholds
}

func (s *server) loadLive() (*live, error) {
	ev, err := s.d.Store.ListEvidence("")
	if err != nil {
		return nil, err
	}
	apps, err := s.d.Store.ListApplications()
	if err != nil {
		return nil, err
	}
	jobCompany := map[string]string{}
	for _, a := range apps {
		if len(a.InterviewLog) == 0 {
			continue
		}
		j, err := s.d.Store.GetJob(a.JobID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		jobCompany[a.JobID] = j.CompanyID
	}
	progress, err := s.progress(ev)
	if err != nil {
		return nil, err
	}
	return &live{
		evidence:   ev,
		apps:       apps,
		progress:   progress,
		company:    pipeline.CompanyLoopWeights(apps, jobCompany),
		thresholds: s.d.Config.Decision,
	}, nil
}

// progress is every track's progress, with the practice accounts' breadth
// blended into live coding, as the scorer computes it.
func (s *server) progress(ev []model.Evidence) (map[string]float64, error) {
	p := tracks.AllProgress(s.d.Tracks, ev, s.now())
	accts, err := s.d.Store.ListPracticeAccounts()
	if err != nil {
		return nil, err
	}
	practice.Apply(p, accts)
	return p, nil
}

// companyWeights returns the interview-log weights of the job's company,
// nil when none were recorded.
func (l *live) companyWeights(j model.Job) map[string]float64 {
	if j.CompanyID == "" {
		return nil
	}
	return l.company[j.CompanyID]
}

// readiness computes the job's readiness and biggest gap now, and its
// decision from the stored fit and filters with the same rule as
// score.Evaluate, so the page and the database agree.
func (l *live) readiness(j model.Job, sc model.Score) (int, string, string) {
	r, gap := score.Readiness(j, l.progress, l.companyWeights(j))
	return r, gap, score.Decide(sc, l.thresholds)
}

// hostAllowed reports whether the request's Host is in Deps.AllowedHosts.
// An empty list allows every host.
func (s *server) hostAllowed(hostport string) bool {
	if len(s.d.AllowedHosts) == 0 {
		return true
	}
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	for _, a := range s.d.AllowedHosts {
		if strings.EqualFold(host, a) {
			return true
		}
	}
	return false
}
