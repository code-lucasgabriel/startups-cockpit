// Package practice reads what the user solved on coding practice sites
// (LeetCode, Codeforces, CSES) so live coding readiness follows real work
// instead of hand-typed entries.
//
// Each platform gives two things: totals weighted by difficulty, which feed
// a breadth score, and, for LeetCode, the dates each problem was accepted,
// which become live coding evidence for the NeetCode 150 items (their ids
// are LeetCode slugs). Session cookies are only sent to their own site and
// never appear in errors.
package practice

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Platform names, also the evidence source of imported solves.
const (
	LeetCode   = model.PlatformLeetCode
	Codeforces = model.PlatformCodeforces
	CSES       = model.PlatformCSES
)

// Platforms lists the supported platforms in display order.
var Platforms = []string{LeetCode, Codeforces, CSES}

// Label is a platform's display name.
func Label(p string) string {
	switch p {
	case LeetCode:
		return "LeetCode"
	case Codeforces:
		return "Codeforces"
	case CSES:
		return "CSES"
	}
	return p
}

// Account is a connected platform, as the store keeps it.
type Account = model.PracticeAccount

// Difficulty buckets shared by every platform.
const (
	Easy   = "easy"
	Medium = "medium"
	Hard   = "hard"
)

// Weight is how much a solve counts toward breadth: a hard problem is worth
// three easy ones.
func Weight(difficulty string) float64 {
	switch difficulty {
	case Easy:
		return 1
	case Hard:
		return 3
	}
	return 2
}

// Breadth targets. PointsTarget is about 300 problems in the usual
// easy/medium/hard mix of an interview prep; RatingFloor and RatingTarget
// map a Codeforces rating onto 0-1 (1000 is a beginner, 2000 is well above
// what interviews ask).
const (
	PointsTarget = 600
	RatingFloor  = 1000
	RatingTarget = 2000
)

// Breadth is how much practice the accounts show, 0-1: the larger of the
// solved volume across platforms and the best contest rating. Either one
// alone shows the skill, so they are not averaged. ok is false when no
// account has synced, so the caller can keep readiness as it was.
func Breadth(accounts []Account) (score float64, ok bool) {
	var points float64
	rating := 0
	for _, a := range accounts {
		if a.SyncedAt.IsZero() {
			continue
		}
		ok = true
		points += a.Points
		rating = max(rating, a.Rating)
	}
	if !ok {
		return 0, false
	}
	volume := math.Min(1, points/PointsTarget)
	r := 0.0
	if rating > 0 {
		r = math.Min(1, math.Max(0, float64(rating-RatingFloor)/(RatingTarget-RatingFloor)))
	}
	return math.Max(volume, r), true
}

// BreadthShare is the part of live coding progress that comes from breadth
// once an account is synced; the rest is NeetCode 150 coverage.
const BreadthShare = 0.4

// Blend combines NeetCode 150 coverage with breadth.
func Blend(coverage, breadth float64) float64 {
	return (1-BreadthShare)*coverage + BreadthShare*breadth
}

// Result is what one sync read from a platform.
type Result struct {
	Solved int
	Points float64
	Rating int
	// Handle is the user name the session cookie logs in as, when the
	// platform tells it; empty otherwise.
	Handle string
	// Accepted holds, per LeetCode slug, the times it was accepted. Only
	// slugs the caller asked for are filled.
	Accepted map[string][]time.Time
}

// ErrExpired means the session cookie no longer logs in.
var ErrExpired = errors.New("cookie expirado ou inválido: copie de novo do navegador")

// Bases are the sites' base URLs; tests point them at fakes. Empty fields
// use the real sites.
type Bases struct {
	LeetCode   string
	Codeforces string
	CSES       string
}

func (b Bases) withDefaults() Bases {
	if b.LeetCode == "" {
		b.LeetCode = "https://leetcode.com"
	}
	if b.Codeforces == "" {
		b.Codeforces = "https://codeforces.com"
	}
	if b.CSES == "" {
		b.CSES = "https://cses.fi"
	}
	return b
}

// Sync reads one account. want is the set of LeetCode slugs whose accepted
// times are needed (the NeetCode 150 items); known is the subset already
// imported, whose full history is not read again: only their recent accepts.
func Sync(ctx context.Context, c *collectors.Client, b Bases, a Account, want, known map[string]bool) (Result, error) {
	b = b.withDefaults()
	switch a.Platform {
	case LeetCode:
		return syncLeetCode(ctx, c, b.LeetCode, a, want, known)
	case Codeforces:
		return syncCodeforces(ctx, c, b.Codeforces, a.Handle)
	case CSES:
		return syncCSES(ctx, c, b.CSES, a.Secret)
	}
	return Result{}, fmt.Errorf("plataforma desconhecida %q", a.Platform)
}

// days keeps one time per calendar day (UTC), the first of each, sorted: a
// problem accepted three times in an afternoon is one practice session.
func days(ts []time.Time) []time.Time {
	sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
	var out []time.Time
	var last string
	for _, t := range ts {
		d := t.UTC().Format(time.DateOnly)
		if d == last {
			continue
		}
		last = d
		out = append(out, t.UTC())
	}
	return out
}

// cookieHeader turns what the user pasted into a Cookie header: either the
// whole header ("a=1; b=2") or only the value of the session cookie named
// name.
func cookieHeader(pasted, name string) string {
	pasted = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(pasted), "Cookie:"))
	if strings.Contains(pasted, "=") {
		return pasted
	}
	return name + "=" + pasted
}

// cookieValue returns the value of cookie name in a Cookie header.
func cookieValue(header, name string) string {
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && k == name {
			return v
		}
	}
	return ""
}

// Apply blends breadth into the live coding progress of a track progress
// map, in place, once any account has synced. Without one, progress is left
// as the tracks computed it.
func Apply(progress map[string]float64, accounts []Account) {
	b, ok := Breadth(accounts)
	if !ok {
		return
	}
	progress[model.TrackLiveCoding] = Blend(progress[model.TrackLiveCoding], b)
}
