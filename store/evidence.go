package store

import (
	"database/sql"
	"fmt"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// AddEvidence records a practice result and returns its id.
func (s *Store) AddEvidence(e model.Evidence) (int64, error) {
	if e.TrackID == "" || e.ItemID == "" {
		return 0, fmt.Errorf("store: add evidence: track and item ids are required")
	}
	r, err := s.DB.Exec(`
INSERT INTO evidence (track_id, item_id, at, minutes, self_score, link, note, next_review)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.TrackID, e.ItemID, fmtTime(e.At), e.Minutes, e.SelfScore, e.Link, e.Note, nullTime(e.NextReview))
	if err != nil {
		return 0, fmt.Errorf("store: add evidence: %w", err)
	}
	return r.LastInsertId()
}

// ListEvidence returns the evidence of a track ("" for every track), oldest
// first.
func (s *Store) ListEvidence(trackID string) ([]model.Evidence, error) {
	q := `SELECT id, track_id, item_id, at, minutes, self_score, link, note, next_review FROM evidence`
	var args []any
	if trackID != "" {
		q += ` WHERE track_id = ?`
		args = append(args, trackID)
	}
	rows, err := s.DB.Query(q+` ORDER BY at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list evidence: %w", err)
	}
	defer rows.Close()
	var out []model.Evidence
	for rows.Next() {
		var e model.Evidence
		var at string
		var next sql.NullString
		if err := rows.Scan(&e.ID, &e.TrackID, &e.ItemID, &at, &e.Minutes, &e.SelfScore, &e.Link, &e.Note, &next); err != nil {
			return nil, fmt.Errorf("store: list evidence: %w", err)
		}
		if e.At, err = parseTime(at); err != nil {
			return nil, err
		}
		if e.NextReview, err = parseNullTime(next); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
