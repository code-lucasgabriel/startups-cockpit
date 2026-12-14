package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/practice"
)

// Practice account form limits.
const (
	maxHandleLen = 100
	maxSecretLen = 8000 // a whole pasted Cookie header
)

// accountView is one platform's card on the tracks page. The cookie itself
// never goes back to the page: only whether one is saved.
type accountView struct {
	Platform  string
	Label     string
	Handle    string
	HasSecret bool
	Connected bool
	SyncedAt  time.Time
	SyncError string
	Solved    int
	Rating    int
	// What the platform asks for.
	WantsHandle bool
	WantsSecret bool
	SecretName  string // the cookie to copy
	SecretHelp  string
}

// liveBreakdown explains the live coding number once an account synced.
type liveBreakdown struct {
	Coverage      float64 // NeetCode 150, from evidence
	Breadth       float64
	Solved        int
	Rating        int
	Share         float64 // part of the progress that comes from breadth
	CoverageShare float64 // the rest, from NeetCode 150 coverage
	PointsTarget  float64
	RatingTarget  int
	Accounts      []accountView // every platform, connected or not
}

var accountHelp = map[string]accountView{
	practice.LeetCode: {WantsHandle: true, WantsSecret: true, SecretName: "LEETCODE_SESSION",
		SecretHelp: "Opcional. Sem ele, o LeetCode só mostra os totais e as últimas 20 soluções; com ele, o cockpit lê a data de cada problema do NeetCode 150 que você resolveu."},
	practice.Codeforces: {WantsHandle: true},
	practice.CSES: {WantsSecret: true, SecretName: "PHPSESSID",
		SecretHelp: "Necessário: o CSES só mostra os problemas resolvidos para quem está logado."},
}

// practiceAccounts builds the account cards, one per platform.
func (s *server) practiceAccounts() ([]accountView, []model.PracticeAccount, error) {
	accts, err := s.d.Store.ListPracticeAccounts()
	if err != nil {
		return nil, nil, err
	}
	var out []accountView
	for _, p := range practice.Platforms {
		v := accountHelp[p]
		v.Platform, v.Label = p, practice.Label(p)
		if i := slices.IndexFunc(accts, func(a model.PracticeAccount) bool { return a.Platform == p }); i >= 0 {
			a := accts[i]
			v.Handle, v.HasSecret, v.Connected = a.Handle, a.Secret != "", a.Connected()
			v.SyncedAt, v.SyncError, v.Solved, v.Rating = a.SyncedAt, a.SyncError, a.Solved, a.Rating
		}
		out = append(out, v)
	}
	return out, accts, nil
}

// handleSaveAccount connects or updates a practice account and syncs it in
// the background.
func (s *server) handleSaveAccount(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("platform")
	v, ok := accountHelp[p]
	if !ok {
		s.renderError(w, http.StatusNotFound, "Plataforma desconhecida.")
		return
	}
	handle := strings.TrimSpace(r.PostForm.Get("handle"))
	secret := strings.TrimSpace(r.PostForm.Get("secret"))
	clear := r.PostForm.Get("clear_secret") != ""
	fail := func(msg string) {
		s.renderTracks(w, r, http.StatusUnprocessableEntity, map[string]string{"account_" + p: msg})
	}
	switch {
	case len(handle) > maxHandleLen:
		fail("Usuário longo demais.")
		return
	case len(secret) > maxSecretLen:
		fail("Cookie longo demais: cole só o valor do cookie ou o cabeçalho Cookie.")
		return
	case strings.ContainsAny(handle, " /?#&"):
		fail("Usuário inválido: use só o nome que aparece no seu perfil.")
		return
	case strings.ContainsAny(secret, "\r\n"):
		fail("O cookie deve ficar em uma linha.")
		return
	}
	if !v.WantsHandle {
		handle = ""
	}
	if !v.WantsSecret {
		secret, clear = "", false
	}
	if err := s.d.Store.SavePracticeAccount(p, handle, secret, clear); err != nil {
		s.serverError(w, err)
		return
	}
	s.startCollection(s.d.SyncPractice)
	redirect(w, r, "/tracks#contas")
}

// handleSyncPractice syncs the connected accounts now, in the background,
// unless a collection is already running.
func (s *server) handleSyncPractice(w http.ResponseWriter, r *http.Request) {
	if s.d.SyncPractice == nil {
		s.renderError(w, http.StatusServiceUnavailable, "Sincronização indisponível neste servidor.")
		return
	}
	s.startCollection(s.d.SyncPractice)
	redirect(w, r, "/tracks#contas")
}

// handleDeleteAccount disconnects a platform. Solves already imported stay.
func (s *server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("platform")
	if _, ok := accountHelp[p]; !ok {
		s.renderError(w, http.StatusNotFound, "Plataforma desconhecida.")
		return
	}
	if err := s.d.Store.DeletePracticeAccount(p); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, "/tracks#contas")
}

// startCollection runs fn in the background unless a collection is already
// running here; the status strip shows it while it runs. It reports
// whether fn was started.
func (s *server) startCollection(fn func(context.Context) error) bool {
	if fn == nil || !s.collecting.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		defer s.collecting.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
		defer cancel()
		if err := fn(ctx); err != nil {
			logf("web: collect: %v", err)
		}
	}()
	return true
}

// practiceCheckEvery is how often the server asks whether the practice
// accounts are due for a sync.
const practiceCheckEvery = time.Minute

// practiceLoop syncs the practice accounts whenever they are due, until ctx
// ends. The first check is right away, so a server started after a while
// catches up at once.
func (s *server) practiceLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if due, err := s.d.PracticeDue(); err != nil {
			logf("web: practice due: %v", err)
		} else if due {
			s.startCollection(s.d.SyncPractice)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
