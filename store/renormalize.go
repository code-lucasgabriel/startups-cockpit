package store

import (
	"fmt"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// UpdateNormalized overwrites only the rule-derived columns of stored jobs
// (family, level, eligibility, contract, currency, salary, skills and
// interview hints), matched by id. Everything else is kept: first and last
// seen, gone_at, text, tags, and the scores, applications and notes that
// point at the job. It returns how many stored jobs were updated.
func (s *Store) UpdateNormalized(jobs []model.Job) (int, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, fmt.Errorf("store: update normalized: %w", err)
	}
	defer rollback(tx)
	stmt, err := tx.Prepare(`UPDATE jobs SET family = ?, seniority = ?, brazil_eligible = ?,
	eligibility_evidence = ?, contract_type = ?, currency = ?, salary_min_usd_year = ?,
	salary_max_usd_year = ?, skills_required = ?, skills_nice = ?, interview_hints = ?
WHERE id = ?`)
	if err != nil {
		return 0, fmt.Errorf("store: update normalized: %w", err)
	}
	defer stmt.Close()
	n := 0
	for _, j := range jobs {
		lists := make([]any, 0, 3)
		for _, l := range [][]string{j.SkillsRequired, j.SkillsNice, j.InterviewHints} {
			v, err := toJSON(l)
			if err != nil {
				return 0, err
			}
			lists = append(lists, v)
		}
		elig := j.BrazilEligible
		if elig == "" {
			elig = model.EligibleUnknown
		}
		args := append([]any{j.Family, string(j.Seniority), string(elig), j.EligibilityEvidence,
			j.ContractType, j.Currency, j.SalaryMinUSDYear, j.SalaryMaxUSDYear}, lists...)
		res, err := stmt.Exec(append(args, j.ID)...)
		if err != nil {
			return 0, fmt.Errorf("store: update normalized %s: %w", j.ID, err)
		}
		if k, err := res.RowsAffected(); err == nil {
			n += int(k)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: update normalized: commit: %w", err)
	}
	return n, nil
}
