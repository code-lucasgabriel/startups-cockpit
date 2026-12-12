package store

import "fmt"

// migrations are applied in order; the database's PRAGMA user_version holds
// how many have run. Never edit an entry once released: append a new one.
var migrations = []string{
	// 1: initial schema.
	`
CREATE TABLE companies (
	id       TEXT PRIMARY KEY,
	name     TEXT NOT NULL,
	domain   TEXT NOT NULL DEFAULT '',
	ats      TEXT NOT NULL DEFAULT '',
	ats_slug TEXT NOT NULL DEFAULT '',
	tags     TEXT NOT NULL DEFAULT 'null',
	source   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX companies_ats ON companies(ats);

CREATE TABLE jobs (
	id                   TEXT PRIMARY KEY,
	company_id           TEXT NOT NULL DEFAULT '',
	company              TEXT NOT NULL DEFAULT '',
	title                TEXT NOT NULL DEFAULT '',
	url                  TEXT NOT NULL DEFAULT '',
	canonical_url        TEXT NOT NULL DEFAULT '',
	dedup_key            TEXT NOT NULL DEFAULT '',
	location             TEXT NOT NULL DEFAULT '',
	family               TEXT NOT NULL DEFAULT '',
	seniority            TEXT NOT NULL DEFAULT '',
	brazil_eligible      TEXT NOT NULL DEFAULT 'unknown',
	eligibility_evidence TEXT NOT NULL DEFAULT '',
	contract_type        TEXT NOT NULL DEFAULT '',
	currency             TEXT NOT NULL DEFAULT '',
	salary_min_usd_year  INTEGER NOT NULL DEFAULT 0,
	salary_max_usd_year  INTEGER NOT NULL DEFAULT 0,
	skills_required      TEXT NOT NULL DEFAULT 'null',
	skills_nice          TEXT NOT NULL DEFAULT 'null',
	tags                 TEXT NOT NULL DEFAULT 'null',
	interview_hints      TEXT NOT NULL DEFAULT 'null',
	description          TEXT NOT NULL DEFAULT '',
	first_seen           TEXT NOT NULL,
	last_seen            TEXT NOT NULL,
	gone_at              TEXT,
	source               TEXT NOT NULL DEFAULT ''
);
CREATE INDEX jobs_first_seen    ON jobs(first_seen);
CREATE INDEX jobs_source_gone   ON jobs(source, gone_at);
CREATE INDEX jobs_canonical_url ON jobs(canonical_url) WHERE canonical_url <> '';
CREATE INDEX jobs_dedup_key     ON jobs(dedup_key) WHERE dedup_key <> '';
CREATE INDEX jobs_family        ON jobs(family);
CREATE INDEX jobs_eligible      ON jobs(brazil_eligible, first_seen);

-- Other ids a stored job was seen under (cross-source or changed-id
-- duplicates), so MarkGone and GetJob can resolve them.
CREATE TABLE job_aliases (
	alias_id TEXT PRIMARY KEY,
	job_id   TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE
);
CREATE INDEX job_aliases_job ON job_aliases(job_id);

CREATE TABLE scores (
	job_id            TEXT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
	fit               INTEGER NOT NULL,
	readiness         INTEGER NOT NULL,
	biggest_gap       TEXT NOT NULL DEFAULT '',
	decision          TEXT NOT NULL DEFAULT '',
	breakdown         TEXT NOT NULL DEFAULT '{}',
	hard_filter_fails TEXT NOT NULL DEFAULT 'null',
	passed            INTEGER NOT NULL,
	verify_location   INTEGER NOT NULL DEFAULT 0,
	scored_at         TEXT NOT NULL
);
CREATE INDEX scores_feed ON scores(passed, fit);

CREATE TABLE applications (
	job_id        TEXT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
	state         TEXT NOT NULL,
	history       TEXT NOT NULL DEFAULT 'null',
	notes         TEXT NOT NULL DEFAULT '',
	interview_log TEXT NOT NULL DEFAULT 'null',
	updated_at    TEXT NOT NULL
);
CREATE INDEX applications_state ON applications(state);

CREATE TABLE evidence (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	track_id    TEXT NOT NULL,
	item_id     TEXT NOT NULL,
	at          TEXT NOT NULL,
	minutes     INTEGER NOT NULL DEFAULT 0,
	self_score  INTEGER NOT NULL DEFAULT 0,
	link        TEXT NOT NULL DEFAULT '',
	note        TEXT NOT NULL DEFAULT '',
	next_review TEXT
);
CREATE INDEX evidence_track_at ON evidence(track_id, at);
CREATE INDEX evidence_next_review ON evidence(next_review);

CREATE TABLE collector_runs (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	source      TEXT NOT NULL,
	started_at  TEXT NOT NULL,
	finished_at TEXT,
	jobs_found  INTEGER NOT NULL DEFAULT 0,
	error       TEXT
);
CREATE INDEX collector_runs_source ON collector_runs(source, started_at);

CREATE TABLE fx_rates (
	date     TEXT NOT NULL,
	currency TEXT NOT NULL,
	per_usd  REAL NOT NULL,
	PRIMARY KEY (date, currency)
);
`,
	// 2: dismissal reasons and what is learned from them.
	`
-- Why a job was dismissed, with a snapshot of the job attributes the
-- learning rules use (family, seniority, skills), taken at dismissal time.
CREATE TABLE dismissals (
	job_id     TEXT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
	reason     TEXT NOT NULL,
	company_id TEXT NOT NULL DEFAULT '',
	company    TEXT NOT NULL DEFAULT '',
	family     TEXT NOT NULL DEFAULT '',
	seniority  TEXT NOT NULL DEFAULT '',
	skills     TEXT NOT NULL DEFAULT 'null',
	at         TEXT NOT NULL
);
CREATE INDEX dismissals_reason ON dismissals(reason);

-- Companies hidden from the feed; key is CompanyKey of their jobs.
CREATE TABLE muted_companies (
	key    TEXT PRIMARY KEY,
	name   TEXT NOT NULL DEFAULT '',
	job_id TEXT NOT NULL DEFAULT '',
	at     TEXT NOT NULL
);

-- Profile suggestions the user chose to ignore, by suggestion id.
CREATE TABLE ignored_suggestions (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL
);
`,
	// 3: startups that raised a recent round, leads for direct outreach.
	`
CREATE TABLE startups (
	id           TEXT PRIMARY KEY,
	name         TEXT NOT NULL,
	domain       TEXT NOT NULL DEFAULT '',
	domain_sure  INTEGER NOT NULL DEFAULT 0,
	brazil       INTEGER NOT NULL DEFAULT 0,
	stage        TEXT NOT NULL DEFAULT '',
	amount       TEXT NOT NULL DEFAULT '',
	investors    TEXT NOT NULL DEFAULT 'null',
	headline     TEXT NOT NULL DEFAULT '',
	news_url     TEXT NOT NULL DEFAULT '',
	outlet       TEXT NOT NULL DEFAULT '',
	round_at     TEXT,
	emails       TEXT NOT NULL DEFAULT 'null',
	careers_url  TEXT NOT NULL DEFAULT '',
	linkedin     TEXT NOT NULL DEFAULT '',
	ats          TEXT NOT NULL DEFAULT '',
	ats_slug     TEXT NOT NULL DEFAULT '',
	checked_at   TEXT,
	check_error  TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL DEFAULT 'new',
	notes        TEXT NOT NULL DEFAULT '',
	contacted_at TEXT,
	first_seen   TEXT NOT NULL
);
CREATE INDEX startups_round_at ON startups(round_at);
`,
	// 4: practice accounts and solves imported from them.
	`
ALTER TABLE evidence ADD COLUMN source TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX evidence_imported ON evidence(source, track_id, item_id, at) WHERE source <> '';

CREATE TABLE practice_accounts (
	platform   TEXT PRIMARY KEY,
	handle     TEXT NOT NULL DEFAULT '',
	secret     TEXT NOT NULL DEFAULT '',
	synced_at  TEXT,
	sync_error TEXT NOT NULL DEFAULT '',
	solved     INTEGER NOT NULL DEFAULT 0,
	points     REAL NOT NULL DEFAULT 0,
	rating     INTEGER NOT NULL DEFAULT 0
);
`,
}

// SchemaVersion returns the number of migrations applied to the database.
func (s *Store) SchemaVersion() (int, error) {
	var v int
	if err := s.DB.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return 0, fmt.Errorf("store: read user_version: %w", err)
	}
	return v, nil
}

// Migrate applies every pending migration, each in its own transaction.
// It is safe to call on an up-to-date database. Open calls it.
func (s *Store) Migrate() error {
	v, err := s.SchemaVersion()
	if err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("store: database schema version %d is newer than this binary (%d)", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		if err := s.applyMigration(i); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(i int) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return fmt.Errorf("store: migration %d: %w", i+1, err)
	}
	defer rollback(tx)
	if _, err := tx.Exec(migrations[i]); err != nil {
		return fmt.Errorf("store: migration %d: %w", i+1, err)
	}
	// PRAGMA takes no bound parameters; i is an int we control.
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
		return fmt.Errorf("store: migration %d: set version: %w", i+1, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: migration %d: commit: %w", i+1, err)
	}
	return nil
}
