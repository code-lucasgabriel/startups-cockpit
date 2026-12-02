package store

import (
	"fmt"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// SaveDismissal records why a job was dismissed, replacing an earlier
// record for the same job. The job must exist.
func (s *Store) SaveDismissal(d model.Dismissal) error {
	if d.Reason == "" {
		return fmt.Errorf("store: save dismissal %s: empty reason", d.JobID)
	}
	skills, err := toJSON(d.Skills)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`
INSERT INTO dismissals (job_id, reason, company_id, company, family, seniority, skills, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(job_id) DO UPDATE SET
	reason = excluded.reason, company_id = excluded.company_id, company = excluded.company,
	family = excluded.family, seniority = excluded.seniority, skills = excluded.skills, at = excluded.at`,
		d.JobID, d.Reason, d.CompanyID, d.Company, d.Family, string(d.Seniority), skills, fmtTime(d.At))
	if err != nil {
		return fmt.Errorf("store: save dismissal %s: %w", d.JobID, err)
	}
	return nil
}

// ListDismissals returns every recorded dismissal, oldest first.
func (s *Store) ListDismissals() ([]model.Dismissal, error) {
	rows, err := s.DB.Query(`SELECT job_id, reason, company_id, company, family, seniority, skills, at
FROM dismissals ORDER BY at, job_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list dismissals: %w", err)
	}
	defer rows.Close()
	var out []model.Dismissal
	for rows.Next() {
		var d model.Dismissal
		var sen, skills, at string
		if err := rows.Scan(&d.JobID, &d.Reason, &d.CompanyID, &d.Company, &d.Family, &sen, &skills, &at); err != nil {
			return nil, fmt.Errorf("store: list dismissals: %w", err)
		}
		d.Seniority = model.Seniority(sen)
		if err := fromJSON(skills, &d.Skills); err != nil {
			return nil, err
		}
		if d.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CompanyKey identifies a job's company for muting: its company id when
// known, else its name, lowercased.
func CompanyKey(j model.Job) string {
	if id := strings.TrimSpace(j.CompanyID); id != "" {
		return strings.ToLower(id)
	}
	return strings.ToLower(strings.TrimSpace(j.Company))
}

// companyKeySQL is CompanyKey in SQL, for a jobs table aliased j.
const companyKeySQL = `(CASE WHEN trim(j.company_id) <> '' THEN lower(trim(j.company_id)) ELSE lower(trim(j.company)) END)`

// MuteCompany hides the jobs of the company with the given key from the
// feed. Muting a muted company keeps the first record.
func (s *Store) MuteCompany(m model.MutedCompany) error {
	if m.Key == "" {
		return fmt.Errorf("store: mute company: empty key")
	}
	_, err := s.DB.Exec(`INSERT INTO muted_companies (key, name, job_id, at) VALUES (?, ?, ?, ?)
ON CONFLICT(key) DO NOTHING`, m.Key, m.Name, m.JobID, fmtTime(m.At))
	if err != nil {
		return fmt.Errorf("store: mute company %s: %w", m.Key, err)
	}
	return nil
}

// UnmuteCompany undoes MuteCompany. It reports whether the company was muted.
func (s *Store) UnmuteCompany(key string) (bool, error) {
	res, err := s.DB.Exec(`DELETE FROM muted_companies WHERE key = ?`, key)
	if err != nil {
		return false, fmt.Errorf("store: unmute company %s: %w", key, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListMutedCompanies returns the muted companies, most recent first.
func (s *Store) ListMutedCompanies() ([]model.MutedCompany, error) {
	rows, err := s.DB.Query(`SELECT key, name, job_id, at FROM muted_companies ORDER BY at DESC, key`)
	if err != nil {
		return nil, fmt.Errorf("store: list muted companies: %w", err)
	}
	defer rows.Close()
	var out []model.MutedCompany
	for rows.Next() {
		var m model.MutedCompany
		var at string
		if err := rows.Scan(&m.Key, &m.Name, &m.JobID, &at); err != nil {
			return nil, fmt.Errorf("store: list muted companies: %w", err)
		}
		if m.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// IgnoreSuggestion records that the user does not want a profile
// suggestion, so it is not offered again.
func (s *Store) IgnoreSuggestion(id string, at time.Time) error {
	if id == "" {
		return fmt.Errorf("store: ignore suggestion: empty id")
	}
	_, err := s.DB.Exec(`INSERT INTO ignored_suggestions (id, at) VALUES (?, ?) ON CONFLICT(id) DO NOTHING`, id, fmtTime(at))
	if err != nil {
		return fmt.Errorf("store: ignore suggestion %s: %w", id, err)
	}
	return nil
}

// IgnoredSuggestions returns the ids of the ignored suggestions.
func (s *Store) IgnoredSuggestions() (map[string]bool, error) {
	rows, err := s.DB.Query(`SELECT id FROM ignored_suggestions`)
	if err != nil {
		return nil, fmt.Errorf("store: ignored suggestions: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: ignored suggestions: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}
