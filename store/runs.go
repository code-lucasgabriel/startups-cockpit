package store

import (
	"database/sql"
	"fmt"
	"time"
)

// SourceStatus is the health of one collector source, from its finished runs.
type SourceStatus struct {
	Source       string
	LastStarted  time.Time
	LastFinished time.Time
	LastFound    int
	LastError    string // "" when the last run succeeded
	// Healthy is true when the last finished run had no error and found at
	// least one job.
	Healthy bool
	// ConsecutiveZero counts the most recent finished runs in a row that
	// found no jobs (failed runs included).
	ConsecutiveZero int
	Runs            int // finished runs on record
}

// StartRun records the start of a collector run and returns its id.
func (s *Store) StartRun(source string, at time.Time) (int64, error) {
	r, err := s.DB.Exec(`INSERT INTO collector_runs (source, started_at) VALUES (?, ?)`, source, fmtTime(at))
	if err != nil {
		return 0, fmt.Errorf("store: start run %s: %w", source, err)
	}
	return r.LastInsertId()
}

// FinishRun records the end of run id with the number of jobs found and the
// run's error, if any.
func (s *Store) FinishRun(id int64, at time.Time, found int, runErr error) error {
	var msg any
	if runErr != nil {
		msg = runErr.Error()
	}
	r, err := s.DB.Exec(`UPDATE collector_runs SET finished_at = ?, jobs_found = ?, error = ? WHERE id = ?`,
		fmtTime(at), found, msg, id)
	if err != nil {
		return fmt.Errorf("store: finish run %d: %w", id, err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fmt.Errorf("store: finish run %d: %w", id, ErrNotFound)
	}
	return nil
}

// SourceHealth returns one status per source that has a finished run,
// ordered by source. Runs that never finished (still running or crashed)
// are ignored.
func (s *Store) SourceHealth() ([]SourceStatus, error) {
	rows, err := s.DB.Query(`
SELECT source, started_at, finished_at, jobs_found, error FROM collector_runs
WHERE finished_at IS NOT NULL
ORDER BY source, started_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: source health: %w", err)
	}
	defer rows.Close()
	var out []SourceStatus
	var cur *SourceStatus
	streak := false // still counting the current zero streak
	for rows.Next() {
		var src, started, finished string
		var found int
		var errMsg sql.NullString
		if err := rows.Scan(&src, &started, &finished, &found, &errMsg); err != nil {
			return nil, fmt.Errorf("store: source health: %w", err)
		}
		if cur == nil || cur.Source != src {
			out = append(out, SourceStatus{Source: src, LastFound: found, LastError: errMsg.String})
			cur = &out[len(out)-1]
			if cur.LastStarted, err = parseTime(started); err != nil {
				return nil, err
			}
			if cur.LastFinished, err = parseTime(finished); err != nil {
				return nil, err
			}
			cur.Healthy = !errMsg.Valid && found > 0
			streak = true
		}
		cur.Runs++
		if streak && found == 0 {
			cur.ConsecutiveZero++
		} else {
			streak = false
		}
	}
	return out, rows.Err()
}

// ActiveRuns returns the sources of runs that started at or after since and
// have not finished, most recent first. A run that crashed never finishes,
// so since bounds how long such a run still counts as running.
func (s *Store) ActiveRuns(since time.Time) ([]string, error) {
	rows, err := s.DB.Query(`
SELECT source FROM collector_runs
WHERE finished_at IS NULL AND started_at >= ?
ORDER BY started_at DESC, id DESC`, fmtTime(since))
	if err != nil {
		return nil, fmt.Errorf("store: active runs: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var src string
		if err := rows.Scan(&src); err != nil {
			return nil, fmt.Errorf("store: active runs: %w", err)
		}
		out = append(out, src)
	}
	return out, rows.Err()
}
