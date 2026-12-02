package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// SaveApplication stores a, replacing the previous record for the job, and
// stamps it updated at at. The job must exist.
func (s *Store) SaveApplication(a model.Application, at time.Time) error {
	if a.State == "" {
		return fmt.Errorf("store: save application %s: empty state", a.JobID)
	}
	hist, err := toJSON(a.History)
	if err != nil {
		return err
	}
	ilog, err := toJSON(a.InterviewLog)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`
INSERT INTO applications (job_id, state, history, notes, interview_log, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(job_id) DO UPDATE SET
	state = excluded.state, history = excluded.history, notes = excluded.notes,
	interview_log = excluded.interview_log, updated_at = excluded.updated_at`,
		a.JobID, a.State, hist, a.Notes, ilog, fmtTime(at))
	if err != nil {
		return fmt.Errorf("store: save application %s: %w", a.JobID, err)
	}
	return nil
}

const appCols = `job_id, state, history, notes, interview_log, updated_at`

func scanApplication(r rowScanner) (model.Application, error) {
	var a model.Application
	var hist, ilog, updated string
	if err := r.Scan(&a.JobID, &a.State, &hist, &a.Notes, &ilog, &updated); err != nil {
		return a, err
	}
	var err error
	if a.UpdatedAt, err = parseTime(updated); err != nil {
		return a, err
	}
	if err := fromJSON(hist, &a.History); err != nil {
		return a, err
	}
	for i := range a.History {
		a.History[i].At = a.History[i].At.UTC()
	}
	return a, fromJSON(ilog, &a.InterviewLog)
}

// GetApplication returns the application for a job, or ErrNotFound.
func (s *Store) GetApplication(jobID string) (model.Application, error) {
	a, err := scanApplication(s.DB.QueryRow(`SELECT `+appCols+` FROM applications WHERE job_id = ?`, jobID))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, fmt.Errorf("store: get application %s: %w", jobID, err)
	}
	return a, nil
}

// ListApplications returns applications in any of states (all when none are
// given), most recently updated first.
func (s *Store) ListApplications(states ...string) ([]model.Application, error) {
	where, args := inClause(nil, nil, "state", states)
	q := `SELECT ` + appCols + ` FROM applications`
	if len(where) > 0 {
		q += " WHERE " + where[0]
	}
	rows, err := s.DB.Query(q+" ORDER BY updated_at DESC, job_id", args...)
	if err != nil {
		return nil, fmt.Errorf("store: list applications: %w", err)
	}
	defer rows.Close()
	var out []model.Application
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list applications: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
