package practice

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
)

// csesSolvedMark is the class of a solved task's icon on the problem list.
// The list only shows it to a logged-in user.
const csesSolvedMark = `class="task-score icon full"`

// csesLoggedOut is the account link shown to a visitor who is not logged in.
const csesLoggedOut = `class="account" href="/login"`

// syncCSES counts the solved tasks on the problem list, read with the
// user's session cookie. CSES has no difficulty labels, so every task
// weighs as a medium.
func syncCSES(ctx context.Context, c *collectors.Client, base, secret string) (Result, error) {
	var res Result
	if strings.TrimSpace(secret) == "" {
		return res, errors.New("cses: cole o cookie da sua sessão")
	}
	body, err := c.Get(ctx, base+"/problemset/", "Cookie", cookieHeader(secret, "PHPSESSID"))
	if err != nil {
		var he *collectors.HTTPError
		if errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden) {
			return res, fmt.Errorf("cses: %w", ErrExpired)
		}
		return res, fmt.Errorf("cses: %w", err)
	}
	page := string(body)
	if strings.Contains(page, csesLoggedOut) {
		return res, fmt.Errorf("cses: %w", ErrExpired)
	}
	res.Solved = strings.Count(page, csesSolvedMark)
	res.Points = float64(res.Solved) * Weight(Medium)
	return res, nil
}
