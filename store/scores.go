package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// FeedFilter narrows Feed. Zero values mean "no filter".
type FeedFilter struct {
	IncludeFiltered  bool      // also jobs that failed a hard filter
	IncludeDismissed bool      // also dismissed jobs and jobs of muted companies
	NewSince         time.Time // first_seen >= NewSince
	MinFit           int
	Family           string
	Limit            int
}

// FeedItem is one row of the feed.
type FeedItem struct {
	Job   model.Job
	Score model.Score
	State string // application state, "" when the job has no application
}

// SaveScore stores sc for its job, replacing any previous score. The job
// must exist.
func (s *Store) SaveScore(sc model.Score, at time.Time) error {
	bd, err := toJSON(sc.Breakdown)
	if err != nil {
		return err
	}
	fails, err := toJSON(sc.HardFilterFails)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`
INSERT INTO scores (job_id, fit, readiness, biggest_gap, decision, breakdown, hard_filter_fails, passed, verify_location, scored_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(job_id) DO UPDATE SET
	fit = excluded.fit, readiness = excluded.readiness, biggest_gap = excluded.biggest_gap,
	decision = excluded.decision, breakdown = excluded.breakdown,
	hard_filter_fails = excluded.hard_filter_fails, passed = excluded.passed,
	verify_location = excluded.verify_location, scored_at = excluded.scored_at`,
		sc.JobID, sc.Fit, sc.Readiness, sc.BiggestGap, sc.Decision, bd, fails,
		sc.Passed(), sc.VerifyLocation, fmtTime(at))
	if err != nil {
		return fmt.Errorf("store: save score %s: %w", sc.JobID, err)
	}
	return nil
}

const scoreCols = `job_id, fit, readiness, biggest_gap, decision, breakdown, hard_filter_fails, verify_location, scored_at`

// scoreScan holds scan targets for one score row.
type scoreScan struct {
	sc            model.Score
	bd, fails, at string
}

func (ss *scoreScan) dest() []any {
	return []any{&ss.sc.JobID, &ss.sc.Fit, &ss.sc.Readiness, &ss.sc.BiggestGap, &ss.sc.Decision,
		&ss.bd, &ss.fails, &ss.sc.VerifyLocation, &ss.at}
}

func (ss *scoreScan) score() (model.Score, time.Time, error) {
	sc := ss.sc
	if err := fromJSON(ss.bd, &sc.Breakdown); err != nil {
		return sc, time.Time{}, err
	}
	if err := fromJSON(ss.fails, &sc.HardFilterFails); err != nil {
		return sc, time.Time{}, err
	}
	at, err := parseTime(ss.at)
	return sc, at, err
}

// GetScore returns the score of a job and when it was computed, or
// ErrNotFound.
func (s *Store) GetScore(jobID string) (model.Score, time.Time, error) {
	var ss scoreScan
	err := s.DB.QueryRow(`SELECT `+scoreCols+` FROM scores WHERE job_id = ?`, jobID).Scan(ss.dest()...)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Score{}, time.Time{}, ErrNotFound
	}
	if err != nil {
		return model.Score{}, time.Time{}, fmt.Errorf("store: get score %s: %w", jobID, err)
	}
	return ss.score()
}

// Feed returns scored, open jobs ordered by fit (desc) then first_seen
// (desc). By default it leaves out jobs that failed a hard filter and jobs
// the user dismissed; unscored jobs never appear.
func (s *Store) Feed(f FeedFilter) ([]FeedItem, error) {
	where := []string{"j.gone_at IS NULL"}
	var args []any
	if !f.IncludeFiltered {
		where = append(where, "s.passed = 1")
	}
	if !f.IncludeDismissed {
		where = append(where, "(a.state IS NULL OR a.state <> ?)")
		args = append(args, model.StateDismissed)
		where = append(where, "NOT EXISTS (SELECT 1 FROM muted_companies m WHERE m.key = "+companyKeySQL+")")
	}
	if !f.NewSince.IsZero() {
		where = append(where, "j.first_seen >= ?")
		args = append(args, fmtTime(f.NewSince))
	}
	if f.MinFit > 0 {
		where = append(where, "s.fit >= ?")
		args = append(args, f.MinFit)
	}
	if f.Family != "" {
		where = append(where, "j.family = ?")
		args = append(args, f.Family)
	}
	q := `SELECT ` + jobColsAs("j") + `, s.` + strings.ReplaceAll(scoreCols, ", ", ", s.") + `, COALESCE(a.state, '')
FROM jobs j
JOIN scores s ON s.job_id = j.id
LEFT JOIN applications a ON a.job_id = j.id
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY s.fit DESC, j.first_seen DESC, j.id`
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: feed: %w", err)
	}
	defer rows.Close()
	var out []FeedItem
	for rows.Next() {
		var js jobScan
		var ss scoreScan
		var it FeedItem
		dest := append(js.dest(), ss.dest()...)
		if err := rows.Scan(append(dest, &it.State)...); err != nil {
			return nil, fmt.Errorf("store: feed: %w", err)
		}
		if it.Job, err = js.job(); err != nil {
			return nil, fmt.Errorf("store: feed: %w", err)
		}
		if it.Score, _, err = ss.score(); err != nil {
			return nil, fmt.Errorf("store: feed: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
