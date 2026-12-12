package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
)

// Codeforces problem ratings that split the difficulty buckets.
const (
	cfMediumFrom = 1300
	cfHardFrom   = 1900
)

func cfDifficulty(rating int) string {
	switch {
	case rating == 0:
		return Medium
	case rating < cfMediumFrom:
		return Easy
	case rating < cfHardFrom:
		return Medium
	}
	return Hard
}

type cfStatus struct {
	Status  string `json:"status"`
	Comment string `json:"comment"`
	Result  []struct {
		Verdict string `json:"verdict"`
		Problem struct {
			ContestID    int    `json:"contestId"`
			ProblemsetID string `json:"problemsetName"`
			Index        string `json:"index"`
			Name         string `json:"name"`
			Rating       int    `json:"rating"`
		} `json:"problem"`
	} `json:"result"`
}

type cfInfo struct {
	Status string `json:"status"`
	Result []struct {
		MaxRating int `json:"maxRating"`
	} `json:"result"`
}

// syncCodeforces reads every accepted submission (all public) and the
// user's highest rating.
func syncCodeforces(ctx context.Context, c *collectors.Client, base, handle string) (Result, error) {
	var res Result
	handle = strings.TrimSpace(handle)
	h := url.QueryEscape(handle)
	body, err := c.Get(ctx, base+"/api/user.status?handle="+h)
	if err != nil {
		return res, cfError(err, handle)
	}
	var st cfStatus
	if err := json.Unmarshal(body, &st); err != nil {
		return res, fmt.Errorf("codeforces: resposta inválida: %w", err)
	}
	if st.Status != "OK" {
		return res, fmt.Errorf("codeforces: %s", st.Comment)
	}
	seen := map[string]bool{}
	for _, s := range st.Result {
		if s.Verdict != "OK" {
			continue
		}
		p := s.Problem
		key := fmt.Sprintf("%d/%s/%s", p.ContestID, p.ProblemsetID, p.Index)
		if seen[key] {
			continue
		}
		seen[key] = true
		res.Solved++
		res.Points += Weight(cfDifficulty(p.Rating))
	}
	body, err = c.Get(ctx, base+"/api/user.info?handles="+h)
	if err != nil {
		return res, cfError(err, handle)
	}
	var info cfInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return res, fmt.Errorf("codeforces: resposta inválida: %w", err)
	}
	if len(info.Result) > 0 {
		res.Rating = info.Result[0].MaxRating
	}
	return res, nil
}

// cfError says plainly when the handle does not exist: the API answers 400.
func cfError(err error, handle string) error {
	var he *collectors.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusBadRequest {
		return fmt.Errorf("codeforces: usuário %q não encontrado", handle)
	}
	return fmt.Errorf("codeforces: %w", err)
}
