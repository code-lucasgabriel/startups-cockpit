// Package app wires the building blocks together: collect, normalize, store,
// score, digest and the scheduler. It does no flag parsing and no printing
// beyond the digest renderers, so both the CLI and tests drive it directly.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/notify"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// DefaultDetectLimit is how many companies without a known ATS are probed
// per discovery run when the discoverer source sets no detect_limit param.
const DefaultDetectLimit = 25

// DetectRetryAfter is how long a company whose ATS was not found waits
// before it is probed again.
const DetectRetryAfter = 30 * 24 * time.Hour

// App holds everything the cockpit needs at runtime.
type App struct {
	Store   *store.Store
	Profile *profile.Profile
	Config  profile.Config
	Dicts   *dictionaries.Dicts
	Tracks  map[string]*tracks.Track
	Client  *collectors.Client
	Now     func() time.Time

	// StatePath is the small JSON file that remembers the last digest and
	// failed ATS detections. Empty keeps the state in memory only.
	StatePath string

	// Scheduler settings, see Run.
	Notifier    notify.Notifier                                  // nil: digests are not sent
	Sleep       func(ctx context.Context, d time.Duration) error // nil: real sleep
	Tick        time.Duration                                    // 0: one minute
	DigestEvery time.Duration                                    // 0: 24h
	// OnCycle, when set, is called after each scheduler cycle with what it
	// did. The CLI logs it; tests use it to stop the loop.
	OnCycle func(CycleReport)

	mu    sync.Mutex
	state *state
}

// Open loads config and profile, opens the database and returns a ready App.
// A relative db_path is resolved against the config file's directory. A
// missing profile is an error unless allowNoProfile is set, in which case an
// empty profile is used (useful for commands that only read the database).
func Open(configPath, profilePath string, allowNoProfile bool) (*App, error) {
	cfg, err := profile.LoadConfig(configPath)
	if err != nil {
		return nil, err
	}
	p, err := profile.LoadProfile(profilePath)
	if err != nil {
		if !(allowNoProfile && errors.Is(err, os.ErrNotExist)) {
			return nil, err
		}
		p = &profile.Profile{}
	}
	dbPath := ResolveDBPath(configPath, cfg.DBPath)
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}
	a, err := New(st, p, cfg)
	if err != nil {
		st.Close()
		return nil, err
	}
	if dbPath != ":memory:" {
		a.StatePath = dbPath + ".state.json"
	}
	return a, nil
}

// ResolveDBPath returns the database path for a config file: db_path
// (default cockpit.db) relative to the config file's directory.
func ResolveDBPath(configPath, dbPath string) string {
	if dbPath == "" {
		dbPath = profile.DefaultConfig().DBPath
	}
	if dbPath == ":memory:" || filepath.IsAbs(dbPath) {
		return dbPath
	}
	return filepath.Join(filepath.Dir(configPath), dbPath)
}

// New builds an App around an open store. It loads the embedded
// dictionaries and tracks and creates the HTTP client from the config.
func New(st *store.Store, p *profile.Profile, cfg profile.Config) (*App, error) {
	d, err := dictionaries.Load()
	if err != nil {
		return nil, err
	}
	tr, err := tracks.Load()
	if err != nil {
		return nil, err
	}
	if p == nil {
		p = &profile.Profile{}
	}
	return &App{
		Store:   st,
		Profile: p,
		Config:  cfg,
		Dicts:   d,
		Tracks:  tr,
		Client:  collectors.NewClient(cfg.UserAgent),
		Now:     time.Now,
	}, nil
}

// Close closes the database.
func (a *App) Close() error {
	if a.Store == nil {
		return nil
	}
	return a.Store.Close()
}

func (a *App) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

// Location returns the profile's timezone, or the local zone when unset or
// unknown. Streaks and "today" are counted in it.
func (a *App) Location() *time.Location {
	if a.Profile != nil && a.Profile.Location.Timezone != "" {
		if loc, err := time.LoadLocation(a.Profile.Location.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

// EffectiveConfig is the config with the exchange rates fixed for the day
// of now: the rates saved by the first collection of that day (or the
// latest earlier day) override the config's, so salaries converted on the
// same day use the same rate.
func (a *App) EffectiveConfig() profile.Config {
	cfg := a.Config
	if a.Store == nil {
		return cfg
	}
	rates, _, err := a.Store.FXOn(a.now())
	if err != nil || len(rates) == 0 {
		return cfg
	}
	fx := maps.Clone(cfg.FX)
	if fx == nil {
		fx = map[string]float64{}
	}
	maps.Copy(fx, rates)
	cfg.FX = fx
	return cfg
}

// fixFX saves the config rates for today unless today already has rates.
func (a *App) fixFX() error {
	if len(a.Config.FX) == 0 {
		return nil
	}
	now := a.now()
	_, day, err := a.Store.FXOn(now)
	if err == nil && sameUTCDay(day, now) {
		return nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return a.Store.SaveFX(now, a.Config.FX)
}

func sameUTCDay(a, b time.Time) bool {
	ay, am, ad := a.UTC().Date()
	by, bm, bd := b.UTC().Date()
	return ay == by && am == bm && ad == bd
}

// state is what the App remembers between runs outside the database.
type state struct {
	LastDigest  time.Time            `json:"last_digest,omitzero"`
	DetectTried map[string]time.Time `json:"detect_tried,omitempty"` // company id -> last failed detection
}

func (a *App) loadState() (*state, error) {
	if a.state != nil {
		return a.state, nil
	}
	s := &state{}
	if a.StatePath != "" {
		b, err := os.ReadFile(a.StatePath)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return nil, err
		default:
			if err := json.Unmarshal(b, s); err != nil {
				return nil, fmt.Errorf("state %s: %w", a.StatePath, err)
			}
		}
	}
	if s.DetectTried == nil {
		s.DetectTried = map[string]time.Time{}
	}
	a.state = s
	return s, nil
}

func (a *App) saveState() error {
	if a.StatePath == "" || a.state == nil {
		return nil
	}
	b, err := json.MarshalIndent(a.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.StatePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.StatePath)
}

// LastDigest returns when the last digest was sent, zero if never.
func (a *App) LastDigest() (time.Time, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.loadState()
	if err != nil {
		return time.Time{}, err
	}
	return s.LastDigest, nil
}

// MarkDigestSent records at as the time of the last digest.
func (a *App) MarkDigestSent(at time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.loadState()
	if err != nil {
		return err
	}
	s.LastDigest = at.UTC()
	return a.saveState()
}
