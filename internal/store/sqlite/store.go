// Package sqlite stores a local CentralWatch workspace in one portable database file.
package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"CentralWatch/internal/domain"
	_ "modernc.org/sqlite"
)

type Store struct {
	db   *sql.DB
	path string
}

type migration struct {
	version int
	apply   func(*sql.Tx) error
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find application data directory: %w", err)
	}
	dir = filepath.Join(dir, "CentralWatch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create application data directory: %w", err)
	}
	return filepath.Join(dir, "centralwatch.db"), nil
}

func Open(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	store := &Store{db: db, path: path}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Backup() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find backup directory: %w", err)
	}
	dir = filepath.Join(dir, "CentralWatch", "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}
	path := filepath.Join(dir, "centralwatch-"+time.Now().UTC().Format("20060102-150405")+".db")
	quoted := strings.ReplaceAll(path, "'", "''")
	if _, err := s.db.Exec("VACUUM INTO '" + quoted + "'"); err != nil {
		return "", fmt.Errorf("create workspace backup: %w", err)
	}
	return path, nil
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON; CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL);`); err != nil {
		return err
	}
	migrations := []migration{{version: 1, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS services (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL, default_base_url TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
			CREATE TABLE IF NOT EXISTS environments (id TEXT PRIMARY KEY, service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE, name TEXT NOT NULL, base_url TEXT NOT NULL, variables_json TEXT NOT NULL DEFAULT '{}', is_production INTEGER NOT NULL DEFAULT 0);
			CREATE TABLE IF NOT EXISTS scenarios (id TEXT PRIMARY KEY, service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE, name TEXT NOT NULL, description TEXT NOT NULL, tags_json TEXT NOT NULL DEFAULT '[]', enabled INTEGER NOT NULL DEFAULT 1, steps_json TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
			CREATE TABLE IF NOT EXISTS runs (id TEXT PRIMARY KEY, scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE, environment_id TEXT NOT NULL REFERENCES environments(id), scenario_name TEXT NOT NULL, environment_name TEXT NOT NULL, status TEXT NOT NULL, started_at TEXT NOT NULL, duration_ms INTEGER NOT NULL, passed_assertions INTEGER NOT NULL, total_assertions INTEGER NOT NULL, explanation TEXT NOT NULL DEFAULT '', step_results_json TEXT NOT NULL DEFAULT '[]');
			CREATE INDEX IF NOT EXISTS runs_by_started_at ON runs(started_at DESC);
		`)
		return err
	}}, {version: 2, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`ALTER TABLE environments ADD COLUMN auth_json TEXT NOT NULL DEFAULT '{}'`)
		return err
	}}, {version: 3, apply: func(tx *sql.Tx) error {
		// Run history is an audit record. Recreate the table without the scenario
		// foreign key so deleting a scenario does not erase its past results.
		_, err := tx.Exec(`
			CREATE TABLE runs_next (id TEXT PRIMARY KEY, scenario_id TEXT NOT NULL, environment_id TEXT NOT NULL REFERENCES environments(id), scenario_name TEXT NOT NULL, environment_name TEXT NOT NULL, status TEXT NOT NULL, started_at TEXT NOT NULL, duration_ms INTEGER NOT NULL, passed_assertions INTEGER NOT NULL, total_assertions INTEGER NOT NULL, explanation TEXT NOT NULL DEFAULT '', step_results_json TEXT NOT NULL DEFAULT '[]');
			INSERT INTO runs_next SELECT id,scenario_id,environment_id,scenario_name,environment_name,status,started_at,duration_ms,passed_assertions,total_assertions,explanation,step_results_json FROM runs;
			DROP TABLE runs;
			ALTER TABLE runs_next RENAME TO runs;
			CREATE INDEX runs_by_started_at ON runs(started_at DESC);
		`)
		return err
	}}, {version: 4, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`ALTER TABLE services ADD COLUMN import_key TEXT NOT NULL DEFAULT ''; ALTER TABLE scenarios ADD COLUMN import_key TEXT NOT NULL DEFAULT ''; CREATE UNIQUE INDEX services_by_import_key ON services(import_key) WHERE import_key <> ''; CREATE UNIQUE INDEX scenarios_by_import_key ON scenarios(import_key) WHERE import_key <> '';`)
		return err
	}}, {version: 5, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`CREATE TABLE schedules (id TEXT PRIMARY KEY, name TEXT NOT NULL, target TEXT NOT NULL, scenario_ids_json TEXT NOT NULL, environment_id TEXT NOT NULL REFERENCES environments(id) ON DELETE CASCADE, interval_minutes INTEGER NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, last_run_at TEXT NOT NULL DEFAULT '', last_status TEXT NOT NULL DEFAULT '', next_run_at TEXT NOT NULL DEFAULT ''); CREATE INDEX schedules_by_next_run ON schedules(enabled, next_run_at);`)
		return err
	}}, {version: 6, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`ALTER TABLE schedules ADD COLUMN alerts_enabled INTEGER NOT NULL DEFAULT 1; ALTER TABLE schedules ADD COLUMN alert_state TEXT NOT NULL DEFAULT ''; CREATE TABLE alert_events (id TEXT PRIMARY KEY, schedule_id TEXT NOT NULL, schedule_name TEXT NOT NULL, kind TEXT NOT NULL, message TEXT NOT NULL, occurred_at TEXT NOT NULL); CREATE INDEX alert_events_by_occurred_at ON alert_events(occurred_at DESC);`)
		return err
	}}, {version: 7, apply: func(tx *sql.Tx) error {
		// Runs are an audit history. Like scenario IDs, environment IDs must not
		// prevent an operator from deleting an obsolete service/environment.
		_, err := tx.Exec(`
			CREATE TABLE runs_next (id TEXT PRIMARY KEY, scenario_id TEXT NOT NULL, environment_id TEXT NOT NULL, scenario_name TEXT NOT NULL, environment_name TEXT NOT NULL, status TEXT NOT NULL, started_at TEXT NOT NULL, duration_ms INTEGER NOT NULL, passed_assertions INTEGER NOT NULL, total_assertions INTEGER NOT NULL, explanation TEXT NOT NULL DEFAULT '', step_results_json TEXT NOT NULL DEFAULT '[]');
			INSERT INTO runs_next SELECT id,scenario_id,environment_id,scenario_name,environment_name,status,started_at,duration_ms,passed_assertions,total_assertions,explanation,step_results_json FROM runs;
			DROP TABLE runs;
			ALTER TABLE runs_next RENAME TO runs;
			CREATE INDEX runs_by_started_at ON runs(started_at DESC);
		`)
		return err
	}}, {version: 8, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`CREATE TABLE scheduler_lease (id INTEGER PRIMARY KEY CHECK (id = 1), holder TEXT NOT NULL, expires_at TEXT NOT NULL);`)
		return err
	}}, {version: 9, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(`ALTER TABLE schedules ADD COLUMN teams_alerts_enabled INTEGER NOT NULL DEFAULT 0; ALTER TABLE schedules ADD COLUMN teams_webhook_secret_ref TEXT NOT NULL DEFAULT '';`)
		return err
	}}}
	for _, item := range migrations {
		var count int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, item.version).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if err := item.apply(tx); err != nil {
			_ = tx.Rollback()
			return err
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, item.version, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ClaimSchedulerLease atomically acquires the single monitoring lease when it
// is free or has expired. The lease prevents foreground and background
// CentralWatch processes from both executing a schedule.
func (s *Store) ClaimSchedulerLease(holder string, now time.Time, duration time.Duration) (bool, error) {
	expiresAt := now.Add(duration).UTC().Format(time.RFC3339Nano)
	current := now.UTC().Format(time.RFC3339Nano)
	result, err := s.db.Exec(`INSERT INTO scheduler_lease(id,holder,expires_at) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET holder=excluded.holder, expires_at=excluded.expires_at WHERE scheduler_lease.holder=excluded.holder OR scheduler_lease.expires_at <= ?`, holder, expiresAt, current)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}

func (s *Store) SaveSchedule(schedule domain.Schedule) error {
	ids, err := json.Marshal(schedule.ScenarioIDs)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO schedules(id,name,target,scenario_ids_json,environment_id,interval_minutes,enabled,alerts_enabled,teams_alerts_enabled,teams_webhook_secret_ref,alert_state,last_run_at,last_status,next_run_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,target=excluded.target,scenario_ids_json=excluded.scenario_ids_json,environment_id=excluded.environment_id,interval_minutes=excluded.interval_minutes,enabled=excluded.enabled,alerts_enabled=excluded.alerts_enabled,teams_alerts_enabled=excluded.teams_alerts_enabled,teams_webhook_secret_ref=excluded.teams_webhook_secret_ref,alert_state=excluded.alert_state,last_run_at=excluded.last_run_at,last_status=excluded.last_status,next_run_at=excluded.next_run_at`, schedule.ID, schedule.Name, schedule.Target, string(ids), schedule.EnvironmentID, schedule.IntervalMinutes, schedule.Enabled, schedule.AlertsEnabled, schedule.TeamsAlertsEnabled, schedule.TeamsWebhookSecretRef, schedule.AlertState, schedule.LastRunAt, schedule.LastStatus, schedule.NextRunAt)
	return err
}

func (s *Store) Schedules() ([]domain.Schedule, error) {
	rows, err := s.db.Query(`SELECT id,name,target,scenario_ids_json,environment_id,interval_minutes,enabled,alerts_enabled,teams_alerts_enabled,teams_webhook_secret_ref,alert_state,last_run_at,last_status,next_run_at FROM schedules ORDER BY next_run_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Schedule{}
	for rows.Next() {
		var item domain.Schedule
		var ids string
		if err := rows.Scan(&item.ID, &item.Name, &item.Target, &ids, &item.EnvironmentID, &item.IntervalMinutes, &item.Enabled, &item.AlertsEnabled, &item.TeamsAlertsEnabled, &item.TeamsWebhookSecretRef, &item.AlertState, &item.LastRunAt, &item.LastStatus, &item.NextRunAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(ids), &item.ScenarioIDs); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) SaveAlertEvent(event domain.AlertEvent) error {
	_, err := s.db.Exec(`INSERT INTO alert_events(id,schedule_id,schedule_name,kind,message,occurred_at) VALUES(?,?,?,?,?,?)`, event.ID, event.ScheduleID, event.ScheduleName, event.Kind, event.Message, event.OccurredAt)
	return err
}

func (s *Store) AlertEvents(limit int) ([]domain.AlertEvent, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := s.db.Query(`SELECT id,schedule_id,schedule_name,kind,message,occurred_at FROM alert_events ORDER BY occurred_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.AlertEvent{}
	for rows.Next() {
		var item domain.AlertEvent
		if err := rows.Scan(&item.ID, &item.ScheduleID, &item.ScheduleName, &item.Kind, &item.Message, &item.OccurredAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) DeleteSchedule(id string) error {
	result, err := s.db.Exec(`DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) Seed() error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM services`).Scan(&count); err != nil || count > 0 {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	service := domain.Service{ID: "events", Name: "Event API", Description: "A sample API workspace", DefaultBaseURL: "http://localhost:8080"}
	_, err := s.db.Exec(`INSERT INTO services (id,name,description,default_base_url,created_at,updated_at) VALUES (?,?,?,?,?,?)`, service.ID, service.Name, service.Description, service.DefaultBaseURL, now, now)
	if err != nil {
		return err
	}
	for _, environment := range []domain.Environment{{ID: "local", ServiceID: "events", Name: "Local", BaseURL: "http://localhost:8080"}, {ID: "staging", ServiceID: "events", Name: "Staging", BaseURL: "https://staging.example.com"}} {
		if err := s.SaveEnvironment(environment); err != nil {
			return err
		}
	}
	return s.SaveScenario(domain.Scenario{ID: "event-create", ServiceID: "events", Name: "A new event can be published", Description: "Create an event and confirm it appears in the event list.", Tags: []string{"Events", "Critical"}, Enabled: true, Steps: []domain.Step{
		{ID: "create", Name: "Create an event", Method: "POST", Path: "/events", Position: 0, Body: map[string]any{"title": "CentralWatch example", "description": "Created by a guided scenario", "date": "2026-07-20T10:00:00Z"}, Captures: []domain.Capture{{Name: "eventId", Path: "event.id"}}, Assertions: []domain.Assertion{{ID: "created", Kind: domain.StatusAssertion, Expected: "201", Message: "Response is created"}}},
		{ID: "list", Name: "Find the new event", Method: "GET", Path: "/events", Position: 1, Assertions: []domain.Assertion{{ID: "available", Kind: domain.StatusAssertion, Expected: "200", Message: "Event list is available"}}},
	}})
}

func (s *Store) SaveEnvironment(environment domain.Environment) error {
	variables, err := json.Marshal(environment.Variables)
	if err != nil {
		return err
	}
	auth, err := json.Marshal(environment.Auth)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO environments(id,service_id,name,base_url,variables_json,auth_json,is_production) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,base_url=excluded.base_url,variables_json=excluded.variables_json,auth_json=excluded.auth_json,is_production=excluded.is_production`, environment.ID, environment.ServiceID, environment.Name, environment.BaseURL, string(variables), string(auth), environment.IsProduction)
	return err
}

func (s *Store) Services() ([]domain.Service, error) {
	rows, err := s.db.Query(`SELECT id,name,description,default_base_url,import_key,created_at,updated_at FROM services ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []domain.Service
	for rows.Next() {
		var item domain.Service
		var created, updated string
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.DefaultBaseURL, &item.ImportKey, &created, &updated); err != nil {
			return nil, err
		}
		item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		item.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) SaveService(service domain.Service) error {
	if service.ID == "" {
		return fmt.Errorf("service id is required")
	}
	if service.Name == "" {
		return fmt.Errorf("service name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.Exec(`INSERT INTO services(id,name,description,default_base_url,import_key,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,default_base_url=excluded.default_base_url,import_key=excluded.import_key,updated_at=excluded.updated_at`, service.ID, service.Name, service.Description, service.DefaultBaseURL, service.ImportKey, now, now)
	return err
}

func (s *Store) Environments() ([]domain.Environment, error) {
	rows, err := s.db.Query(`SELECT id,service_id,name,base_url,variables_json,auth_json,is_production FROM environments ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []domain.Environment
	for rows.Next() {
		var item domain.Environment
		var variables, auth string
		var production int
		if err := rows.Scan(&item.ID, &item.ServiceID, &item.Name, &item.BaseURL, &variables, &auth, &production); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(variables), &item.Variables); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(auth), &item.Auth); err != nil {
			return nil, err
		}
		if item.Auth.Type == "" {
			item.Auth.Type = domain.NoAuth
		}
		item.IsProduction = production == 1
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Environment(id string) (domain.Environment, error) {
	items, err := s.Environments()
	if err != nil {
		return domain.Environment{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.Environment{}, sql.ErrNoRows
}

func (s *Store) SaveScenario(scenario domain.Scenario) error {
	if scenario.ID == "" {
		return fmt.Errorf("scenario id is required")
	}
	if scenario.Name == "" {
		return fmt.Errorf("scenario name is required")
	}
	tags, err := json.Marshal(scenario.Tags)
	if err != nil {
		return err
	}
	steps, err := json.Marshal(scenario.Steps)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.Exec(`INSERT INTO scenarios(id,service_id,name,description,tags_json,enabled,steps_json,import_key,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,tags_json=excluded.tags_json,enabled=excluded.enabled,steps_json=excluded.steps_json,import_key=excluded.import_key,updated_at=excluded.updated_at`, scenario.ID, scenario.ServiceID, scenario.Name, scenario.Description, string(tags), scenario.Enabled, string(steps), scenario.ImportKey, now, now)
	return err
}

func (s *Store) Scenarios() ([]domain.Scenario, error) {
	rows, err := s.db.Query(`SELECT id,service_id,name,description,tags_json,enabled,steps_json,import_key,created_at,updated_at FROM scenarios ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []domain.Scenario
	for rows.Next() {
		var item domain.Scenario
		var tags, steps, created, updated string
		var enabled int
		if err := rows.Scan(&item.ID, &item.ServiceID, &item.Name, &item.Description, &tags, &enabled, &steps, &item.ImportKey, &created, &updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(tags), &item.Tags); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(steps), &item.Steps); err != nil {
			return nil, err
		}
		item.Enabled = enabled == 1
		item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		item.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Scenario(id string) (domain.Scenario, error) {
	items, err := s.Scenarios()
	if err != nil {
		return domain.Scenario{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.Scenario{}, sql.ErrNoRows
}

func (s *Store) DeleteScenario(id string) error {
	result, err := s.db.Exec(`DELETE FROM scenarios WHERE id = ?`, id)
	if err != nil {
		return err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ScenarioHasRuns reports whether deleting an editable definition will leave
// historical results behind. Runs deliberately do not cascade on deletion.
func (s *Store) ScenarioHasRuns(id string) (bool, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM runs WHERE scenario_id = ?`, id).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Store) DeleteService(id string) error {
	result, err := s.db.Exec(`DELETE FROM services WHERE id = ?`, id)
	if err != nil {
		return err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) SaveRun(run domain.Run) error {
	steps, err := json.Marshal(run.StepResults)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO runs(id,scenario_id,environment_id,scenario_name,environment_name,status,started_at,duration_ms,passed_assertions,total_assertions,explanation,step_results_json) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, run.ID, run.ScenarioID, run.EnvironmentID, run.ScenarioName, run.EnvironmentName, run.Status, run.StartedAt, run.DurationMS, run.PassedAssertions, run.TotalAssertions, run.Explanation, string(steps))
	return err
}

func (s *Store) Runs(limit int) ([]domain.RunSummary, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT id,scenario_id,scenario_name,environment_name,status,started_at,duration_ms,passed_assertions,total_assertions,explanation FROM runs ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []domain.RunSummary
	for rows.Next() {
		var item domain.RunSummary
		if err := rows.Scan(&item.ID, &item.ScenarioID, &item.ScenarioName, &item.EnvironmentName, &item.Status, &item.StartedAt, &item.DurationMS, &item.PassedAssertions, &item.TotalAssertions, &item.Explanation); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Run(id string) (domain.Run, error) {
	var run domain.Run
	var status string
	var steps string
	err := s.db.QueryRow(`SELECT id,scenario_id,environment_id,scenario_name,environment_name,status,started_at,duration_ms,passed_assertions,total_assertions,explanation,step_results_json FROM runs WHERE id = ?`, id).Scan(
		&run.ID, &run.ScenarioID, &run.EnvironmentID, &run.ScenarioName, &run.EnvironmentName, &status, &run.StartedAt, &run.DurationMS, &run.PassedAssertions, &run.TotalAssertions, &run.Explanation, &steps,
	)
	if err != nil {
		return domain.Run{}, err
	}
	run.Status = domain.RunStatus(status)
	if err := json.Unmarshal([]byte(steps), &run.StepResults); err != nil {
		return domain.Run{}, err
	}
	return run, nil
}
