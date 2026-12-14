package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/notify"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// DefaultEvery is the collection interval of a source with no valid every.
const DefaultEvery = 24 * time.Hour

// ErrNoSources is returned by Run when no source is enabled.
var ErrNoSources = errors.New("nenhuma fonte habilitada em config.yaml")

// CycleReport is what one scheduler cycle did.
type CycleReport struct {
	At         time.Time
	Due        []string
	Collect    *CollectReport // nil when nothing was due
	CollectErr error
	DigestSent bool
	Digest     *Digest // the digest sent, if any
	DigestErr  error
}

// Every returns a source's collection interval: its every field as a Go
// duration, or DefaultEvery when empty, invalid or not positive.
func Every(s profile.Source) time.Duration {
	d, err := time.ParseDuration(s.Every)
	if err != nil || d <= 0 {
		return DefaultEvery
	}
	return d
}

// DueSources returns the enabled sources whose last finished run started
// at least their every ago, or that never ran.
func (a *App) DueSources() ([]string, error) {
	health, err := a.Store.SourceHealth()
	if err != nil {
		return nil, err
	}
	last := map[string]time.Time{}
	for _, h := range health {
		last[h.Source] = h.LastStarted
	}
	now := a.now()
	var due []string
	for _, s := range a.Config.Sources {
		if !s.Enabled || s.Name == PracticeSource {
			continue
		}
		t, ok := last[s.Name]
		if !ok || now.Sub(t) >= Every(s) {
			due = append(due, s.Name)
		}
	}
	if ok, err := a.practiceDue(last[PracticeSource]); err != nil {
		return nil, err
	} else if ok {
		due = append(due, PracticeSource)
	}
	return due, nil
}

// PracticeDue reports whether the practice accounts should sync: one is
// connected and the last sync, failed or not, started PracticeEvery ago or
// never ran.
func (a *App) PracticeDue() (bool, error) {
	health, err := a.Store.SourceHealth()
	if err != nil {
		return false, err
	}
	var last time.Time
	for _, h := range health {
		if h.Source == PracticeSource {
			last = h.LastStarted
		}
	}
	return a.practiceDue(last)
}

func (a *App) practiceDue(last time.Time) (bool, error) {
	ok, err := a.practiceConnected()
	if err != nil || !ok {
		return false, err
	}
	return last.IsZero() || a.now().Sub(last) >= PracticeEvery, nil
}

// SendDigest builds the digest since the given time (zero: since the last
// digest), sends it with n and records it as sent. An empty digest is not
// sent. It returns the digest and whether it was sent.
func (a *App) SendDigest(ctx context.Context, n notify.Notifier, since time.Time) (Digest, bool, error) {
	d, err := a.Digest(since)
	if err != nil {
		return d, false, err
	}
	if d.Empty() {
		return d, false, nil
	}
	if n == nil {
		return d, false, notify.ErrNotConfigured
	}
	if err := n.Send(ctx, d.Message()); err != nil {
		return d, false, err
	}
	return d, true, a.MarkDigestSent(d.Generated)
}

func (a *App) digestDue() (bool, error) {
	every := a.DigestEvery
	if every <= 0 {
		every = 24 * time.Hour
	}
	last, err := a.LastDigest()
	if err != nil {
		return false, err
	}
	return last.IsZero() || a.now().Sub(last) >= every, nil
}

// Run is the scheduler loop. Every Tick (default one minute) it collects
// the enabled sources that are due (see DueSources) and, when a Notifier is
// set and DigestEvery (default 24h) has passed since the last digest, sends
// the digest. It returns nil when ctx is cancelled. Errors inside a cycle
// are reported through OnCycle and do not stop the loop.
func (a *App) Run(ctx context.Context) error {
	enabled := 0
	for _, s := range a.Config.Sources {
		if s.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		return ErrNoSources
	}
	tick := a.Tick
	if tick <= 0 {
		tick = time.Minute
	}
	sleep := a.Sleep
	if sleep == nil {
		sleep = realSleep
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		rep := a.cycle(ctx)
		if a.OnCycle != nil {
			a.OnCycle(rep)
		}
		if err := sleep(ctx, tick); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

func (a *App) cycle(ctx context.Context) CycleReport {
	rep := CycleReport{At: a.now()}
	due, err := a.DueSources()
	if err != nil {
		rep.CollectErr = err
		return rep
	}
	rep.Due = due
	if len(due) > 0 {
		cr, err := a.Collect(ctx, due...)
		rep.Collect, rep.CollectErr = &cr, err
	}
	if a.Notifier == nil || ctx.Err() != nil {
		return rep
	}
	ok, err := a.digestDue()
	if err != nil || !ok {
		rep.DigestErr = err
		return rep
	}
	d, sent, err := a.SendDigest(ctx, a.Notifier, time.Time{})
	if err != nil {
		rep.DigestErr = fmt.Errorf("digest: %w", err)
	}
	rep.DigestSent = sent
	if sent {
		rep.Digest = &d
	}
	return rep
}

func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
