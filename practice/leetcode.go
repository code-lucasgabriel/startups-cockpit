package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
)

// lcRecentLimit is how many recent accepted submissions LeetCode shows to
// anyone; it ignores larger limits.
const lcRecentLimit = 20

// lcMaxPages caps the submission pages read per problem (20 per page).
const lcMaxPages = 5

// lcAccepted is LeetCode's status code for an accepted submission.
const lcAccepted = 10

const lcPublicQuery = `query($u: String!, $n: Int!) {
  matchedUser(username: $u) { submitStatsGlobal { acSubmissionNum { difficulty count } } }
  recentAcSubmissionList(username: $u, limit: $n) { titleSlug timestamp }
}`

const lcRecentQuery = `query($u: String!, $n: Int!) {
  recentAcSubmissionList(username: $u, limit: $n) { titleSlug timestamp }
}`

const lcSubmissionsQuery = `query($slug: String!, $offset: Int!, $limit: Int!, $status: Int) {
  questionSubmissionList(offset: $offset, limit: $limit, questionSlug: $slug, status: $status) {
    hasNext
    submissions { timestamp statusDisplay }
  }
}`

type gqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type gqlError struct {
	Message string `json:"message"`
}

// syncLeetCode reads a LeetCode account. With the session cookie it reads
// the full solved list, every accepted time of the wanted slugs not yet
// known, and the last accepted submissions, which carry the new accepts of
// known slugs. With only the user name it reads the public totals and the
// last accepted submissions.
func syncLeetCode(ctx context.Context, c *collectors.Client, base string, a Account, want, known map[string]bool) (Result, error) {
	if strings.TrimSpace(a.Secret) != "" {
		return lcPrivate(ctx, c, base, a.Secret, want, known)
	}
	return lcPublic(ctx, c, base, strings.TrimSpace(a.Handle), want)
}

func lcPublic(ctx context.Context, c *collectors.Client, base, handle string, want map[string]bool) (Result, error) {
	var res Result
	var out struct {
		Data struct {
			MatchedUser *struct {
				SubmitStatsGlobal struct {
					AcSubmissionNum []struct {
						Difficulty string `json:"difficulty"`
						Count      int    `json:"count"`
					} `json:"acSubmissionNum"`
				} `json:"submitStatsGlobal"`
			} `json:"matchedUser"`
			Recent []struct {
				TitleSlug string `json:"titleSlug"`
				Timestamp string `json:"timestamp"`
			} `json:"recentAcSubmissionList"`
		} `json:"data"`
	}
	if err := lcGraphQL(ctx, c, base, "", "", lcPublicQuery, map[string]any{"u": handle, "n": lcRecentLimit}, &out); err != nil {
		return res, err
	}
	if out.Data.MatchedUser == nil {
		return res, fmt.Errorf("leetcode: usuário %q não encontrado", handle)
	}
	for _, n := range out.Data.MatchedUser.SubmitStatsGlobal.AcSubmissionNum {
		d := strings.ToLower(n.Difficulty)
		if d == "all" {
			res.Solved = n.Count
			continue
		}
		res.Points += float64(n.Count) * Weight(d)
	}
	acc := map[string][]time.Time{}
	for _, r := range out.Data.Recent {
		if !want[r.TitleSlug] {
			continue
		}
		t, err := unixString(r.Timestamp)
		if err != nil {
			continue
		}
		acc[r.TitleSlug] = append(acc[r.TitleSlug], t)
	}
	res.Accepted = dedupDays(acc)
	return res, nil
}

type lcAll struct {
	UserName string `json:"user_name"`
	Pairs    []struct {
		Stat struct {
			Slug string `json:"question__title_slug"`
		} `json:"stat"`
		Status     *string `json:"status"`
		Difficulty struct {
			Level int `json:"level"`
		} `json:"difficulty"`
	} `json:"stat_status_pairs"`
}

func lcPrivate(ctx context.Context, c *collectors.Client, base, secret string, want, known map[string]bool) (Result, error) {
	var res Result
	cookie := cookieHeader(secret, "LEETCODE_SESSION")
	csrf := cookieValue(cookie, "csrftoken")
	body, err := c.Get(ctx, base+"/api/problems/all/", "Cookie", cookie, "Referer", base+"/problemset/")
	if err != nil {
		return res, lcError(err)
	}
	var all lcAll
	if err := json.Unmarshal(body, &all); err != nil {
		return res, fmt.Errorf("leetcode: resposta inválida: %w", err)
	}
	if all.UserName == "" {
		return res, fmt.Errorf("leetcode: %w", ErrExpired)
	}
	res.Handle = all.UserName
	var solved []string
	for _, p := range all.Pairs {
		if p.Status == nil || *p.Status != "ac" {
			continue
		}
		res.Solved++
		res.Points += Weight(lcLevel(p.Difficulty.Level))
		if want[p.Stat.Slug] && !known[p.Stat.Slug] {
			solved = append(solved, p.Stat.Slug)
		}
	}
	sort.Strings(solved)
	acc := map[string][]time.Time{}
	var failed []string
	for _, slug := range solved {
		ts, err := lcAcceptedTimes(ctx, c, base, cookie, csrf, slug)
		if errors.Is(err, ErrExpired) || ctx.Err() != nil {
			return res, errors.Join(err, ctx.Err())
		}
		if err != nil || len(ts) == 0 {
			failed = append(failed, slug)
			continue
		}
		acc[slug] = ts
	}
	// The last accepts carry new solves of slugs already known.
	recent, rerr := lcRecent(ctx, c, base, cookie, csrf, all.UserName, want)
	for slug, ts := range recent {
		acc[slug] = append(acc[slug], ts...)
	}
	res.Accepted = dedupDays(acc)
	var errs []error
	if len(failed) > 0 {
		errs = append(errs, fmt.Errorf("leetcode: sem data de aceite para %d problema(s): %s", len(failed), strings.Join(failed, ", ")))
	}
	if rerr != nil {
		errs = append(errs, rerr)
	}
	return res, errors.Join(errs...)
}

// lcRecent reads the user's last accepted submissions of the wanted slugs.
func lcRecent(ctx context.Context, c *collectors.Client, base, cookie, csrf, user string, want map[string]bool) (map[string][]time.Time, error) {
	var out struct {
		Data struct {
			Recent []struct {
				TitleSlug string `json:"titleSlug"`
				Timestamp string `json:"timestamp"`
			} `json:"recentAcSubmissionList"`
		} `json:"data"`
	}
	if err := lcGraphQL(ctx, c, base, cookie, csrf, lcRecentQuery, map[string]any{"u": user, "n": lcRecentLimit}, &out); err != nil {
		return nil, err
	}
	acc := map[string][]time.Time{}
	for _, r := range out.Data.Recent {
		if !want[r.TitleSlug] {
			continue
		}
		if t, err := unixString(r.Timestamp); err == nil {
			acc[r.TitleSlug] = append(acc[r.TitleSlug], t)
		}
	}
	return acc, nil
}

func lcAcceptedTimes(ctx context.Context, c *collectors.Client, base, cookie, csrf, slug string) ([]time.Time, error) {
	var out []time.Time
	for page := 0; page < lcMaxPages; page++ {
		var resp struct {
			Data struct {
				List *struct {
					HasNext     bool `json:"hasNext"`
					Submissions []struct {
						Timestamp     string `json:"timestamp"`
						StatusDisplay string `json:"statusDisplay"`
					} `json:"submissions"`
				} `json:"questionSubmissionList"`
			} `json:"data"`
		}
		vars := map[string]any{"slug": slug, "offset": page * 20, "limit": 20, "status": lcAccepted}
		if err := lcGraphQL(ctx, c, base, cookie, csrf, lcSubmissionsQuery, vars, &resp); err != nil {
			return out, err
		}
		if resp.Data.List == nil {
			return out, fmt.Errorf("leetcode: %w", ErrExpired)
		}
		for _, s := range resp.Data.List.Submissions {
			if s.StatusDisplay != "" && s.StatusDisplay != "Accepted" {
				continue
			}
			if t, err := unixString(s.Timestamp); err == nil {
				out = append(out, t)
			}
		}
		if !resp.Data.List.HasNext {
			break
		}
	}
	return out, nil
}

// lcGraphQL posts a query and decodes the answer into out. GraphQL errors
// become a Go error.
func lcGraphQL(ctx context.Context, c *collectors.Client, base, cookie, csrf, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(gqlRequest{Query: query, Variables: vars})
	if err != nil {
		return err
	}
	h := []string{"Content-Type", "application/json", "Referer", base + "/"}
	if cookie != "" {
		h = append(h, "Cookie", cookie)
	}
	if csrf != "" {
		h = append(h, "X-CSRFToken", csrf)
	}
	resp, err := c.Post(ctx, base+"/graphql/", body, h...)
	if err != nil {
		return lcError(err)
	}
	if err := json.Unmarshal(resp, out); err != nil {
		return fmt.Errorf("leetcode: resposta inválida: %w", err)
	}
	var e struct {
		Errors []gqlError `json:"errors"`
	}
	_ = json.Unmarshal(resp, &e)
	if len(e.Errors) > 0 {
		return fmt.Errorf("leetcode: %s", e.Errors[0].Message)
	}
	return nil
}

func lcError(err error) error {
	var he *collectors.HTTPError
	if errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden) {
		return fmt.Errorf("leetcode: %w", ErrExpired)
	}
	return fmt.Errorf("leetcode: %w", err)
}

func lcLevel(level int) string {
	switch level {
	case 1:
		return Easy
	case 3:
		return Hard
	}
	return Medium
}

func unixString(s string) (time.Time, error) {
	var n int64
	if _, err := fmt.Sscan(s, &n); err != nil {
		return time.Time{}, err
	}
	return time.Unix(n, 0).UTC(), nil
}

func dedupDays(acc map[string][]time.Time) map[string][]time.Time {
	out := make(map[string][]time.Time, len(acc))
	for k, v := range acc {
		out[k] = days(v)
	}
	return out
}
