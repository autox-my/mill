// Package store implements persistent SQLite storage for slices, leases, and run events.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/autox-my/mill/internal/domain"
	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS slices (
	id TEXT PRIMARY KEY,
	repo TEXT NOT NULL,
	title TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'feature',
	claims_json TEXT NOT NULL DEFAULT '[]',
	needs_json TEXT NOT NULL DEFAULT '[]',
	intent_lock TEXT NOT NULL DEFAULT '',
	branch TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL,
	owner TEXT NOT NULL DEFAULT '',
	lease_expires_at TEXT,
	attempt INTEGER NOT NULL DEFAULT 0,
	last_verdict TEXT NOT NULL DEFAULT 'pending',
	risk TEXT NOT NULL DEFAULT 'low',
	block_reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS run_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slice_id TEXT NOT NULL REFERENCES slices(id) ON DELETE CASCADE,
	harness TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	phase TEXT NOT NULL,
	verdict TEXT NOT NULL,
	duration_sec INTEGER NOT NULL DEFAULT 0,
	tokens_in INTEGER NOT NULL DEFAULT 0,
	tokens_out INTEGER NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0,
	amendments INTEGER NOT NULL DEFAULT 0,
	footprint_findings INTEGER NOT NULL DEFAULT 0,
	req_diff_direction TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	evidence_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_run_events_slice_id ON run_events(slice_id, id DESC);
`

// Store persists mill slices and run ledger events in SQLite.
type Store struct {
	db *sql.DB
}

// Open opens or initializes the SQLite database at path.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: db path is required", domain.ErrInvalidInput)
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single connection serializes writers cleanly in pure-Go SQLite without SQLITE_BUSY flakes.
	db.SetMaxOpenConns(1)

	if err := initDB(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func initDB(db *sql.DB) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return fmt.Errorf("exec %q: %w", p, err)
		}
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	if err := ensureSliceRiskColumn(db); err != nil {
		return fmt.Errorf("migrate slice risk: %w", err)
	}
	if err := ensureRunTelemetryColumns(db); err != nil {
		return fmt.Errorf("migrate run telemetry: %w", err)
	}
	return nil
}

func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make(map[string]bool)
	for rows.Next() {
		var (
			cid     int
			name    string
			colType string
			notNull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func ensureSliceRiskColumn(db *sql.DB) error {
	cols, err := tableColumns(db, "slices")
	if err != nil {
		return err
	}
	migrations := []struct {
		col string
		ddl string
	}{
		{"risk", `ALTER TABLE slices ADD COLUMN risk TEXT NOT NULL DEFAULT 'low'`},
		{"needs_json", `ALTER TABLE slices ADD COLUMN needs_json TEXT NOT NULL DEFAULT '[]'`},
		{"block_reason", `ALTER TABLE slices ADD COLUMN block_reason TEXT NOT NULL DEFAULT ''`},
		{"kind", `ALTER TABLE slices ADD COLUMN kind TEXT NOT NULL DEFAULT 'feature'`},
	}
	for _, m := range migrations {
		if cols[m.col] {
			continue
		}
		if _, err := db.Exec(m.ddl); err != nil {
			return err
		}
	}
	return nil
}

func ensureRunTelemetryColumns(db *sql.DB) error {
	cols, err := tableColumns(db, "run_events")
	if err != nil {
		return err
	}
	migrations := []struct {
		col string
		ddl string
	}{
		{"tokens_in", `ALTER TABLE run_events ADD COLUMN tokens_in INTEGER NOT NULL DEFAULT 0`},
		{"tokens_out", `ALTER TABLE run_events ADD COLUMN tokens_out INTEGER NOT NULL DEFAULT 0`},
		{"cost_usd", `ALTER TABLE run_events ADD COLUMN cost_usd REAL NOT NULL DEFAULT 0`},
		{"actor", `ALTER TABLE run_events ADD COLUMN actor TEXT NOT NULL DEFAULT ''`},
		{"evidence_json", `ALTER TABLE run_events ADD COLUMN evidence_json TEXT NOT NULL DEFAULT '[]'`},
	}
	for _, m := range migrations {
		if cols[m.col] {
			continue
		}
		if _, err := db.Exec(m.ddl); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the underlying SQLite handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// CreateSlice inserts a new slice into the board.
func (s *Store) CreateSlice(ctx context.Context, sl domain.Slice) error {
	if err := domain.ValidateSliceCreate(sl); err != nil {
		return err
	}
	if sl.State == "" {
		sl.State = domain.StateSpec
	}
	if sl.LastVerdict == "" {
		sl.LastVerdict = domain.VerdictPending
	}
	sl.Risk = domain.NormalizeRisk(sl.Risk)
	kind, err := domain.NormalizeKind(sl.Kind)
	if err != nil {
		return err
	}
	sl.Kind = kind
	sl.Needs = domain.NormalizeStringList(sl.Needs)
	now := time.Now().UTC()
	if sl.CreatedAt.IsZero() {
		sl.CreatedAt = now
	}
	if sl.UpdatedAt.IsZero() {
		sl.UpdatedAt = sl.CreatedAt
	}
	claimsJSON, err := marshalStringSlice(sl.Claims)
	if err != nil {
		return err
	}
	needsJSON, err := marshalStringSlice(sl.Needs)
	if err != nil {
		return err
	}
	return s.withTx(ctx, func(tx sqlRunner) error {
		if len(sl.Needs) > 0 {
			all, err := loadSliceMapTx(ctx, tx)
			if err != nil {
				return err
			}
			if err := domain.ValidateNeeds(sl.ID, sl.Needs, all); err != nil {
				return err
			}
		}
		const q = `
			INSERT INTO slices (id, repo, title, kind, claims_json, needs_json, intent_lock, branch, state, owner, lease_expires_at, attempt, last_verdict, risk, block_reason, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		_, err := tx.ExecContext(ctx, q,
			sl.ID, sl.Repo, sl.Title, string(sl.Kind), claimsJSON, needsJSON, sl.IntentLock, sl.Branch,
			string(sl.State), sl.Owner, formatOptTime(sl.LeaseExpiresAt), sl.Attempt,
			string(sl.LastVerdict), string(sl.Risk), strings.TrimSpace(sl.BlockReason),
			formatTime(sl.CreatedAt), formatTime(sl.UpdatedAt),
		)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE constraint failed") {
				return fmt.Errorf("%w: slice %s", domain.ErrAlreadyExists, sl.ID)
			}
			return fmt.Errorf("insert slice: %w", err)
		}
		return nil
	})
}

const sliceSelectCols = `id, repo, title, kind, claims_json, needs_json, intent_lock, branch, state, owner, lease_expires_at, attempt, last_verdict, risk, block_reason, created_at, updated_at`

// GetSlice fetches a slice by ID.
func (s *Store) GetSlice(ctx context.Context, id string) (domain.Slice, error) {
	return getSliceTx(ctx, s.db, id)
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getSliceTx(ctx context.Context, q queryRower, id string) (domain.Slice, error) {
	stmt := `SELECT ` + sliceSelectCols + ` FROM slices WHERE id = ?`
	sl, err := scanSlice(q.QueryRowContext(ctx, stmt, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Slice{}, fmt.Errorf("%w: slice %s", domain.ErrNotFound, id)
	}
	if err != nil {
		return domain.Slice{}, fmt.Errorf("get slice %s: %w", id, err)
	}
	return sl, nil
}

type sqlRunner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadSliceMapTx(ctx context.Context, tx sqlRunner) (map[string]domain.Slice, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+sliceSelectCols+` FROM slices ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("load slice map: %w", err)
	}
	defer rows.Close()
	out := make(map[string]domain.Slice)
	for rows.Next() {
		sl, err := scanSlice(rows)
		if err != nil {
			return nil, fmt.Errorf("scan slice: %w", err)
		}
		out[sl.ID] = sl
	}
	return out, rows.Err()
}

// ListSlices returns slices ordered by creation time, optionally filtered by state.
func (s *Store) ListSlices(ctx context.Context, stateFilter string) ([]domain.Slice, error) {
	query := `SELECT ` + sliceSelectCols + ` FROM slices`
	var args []any
	if strings.TrimSpace(stateFilter) != "" {
		if !domain.ValidState(domain.SliceState(stateFilter)) {
			return nil, domain.UnknownStateError(domain.SliceState(stateFilter))
		}
		query += " WHERE state = ?"
		args = append(args, stateFilter)
	}
	query += " ORDER BY created_at ASC, id ASC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list slices: %w", err)
	}
	defer rows.Close()

	var out []domain.Slice
	for rows.Next() {
		sl, err := scanSlice(rows)
		if err != nil {
			return nil, fmt.Errorf("scan slice: %w", err)
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}

// ClaimSlice atomically acquires or renews a lease on a slice for owner.
func (s *Store) ClaimSlice(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	if err := domain.ValidateClaim(id, owner, ttl); err != nil {
		return domain.Slice{}, err
	}
	nowUTC := normalizeTime(now)
	var updated domain.Slice

	err := s.withTx(ctx, func(tx sqlRunner) error {
		sl, err := getSliceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if sl.State == domain.StateMerged {
			return fmt.Errorf("%w: cannot claim terminal merged slice %s", domain.ErrInvalidTransition, sl.ID)
		}
		if len(sl.Needs) > 0 {
			all, err := loadSliceMapTx(ctx, tx)
			if err != nil {
				return err
			}
			if unmet := domain.UnmetNeeds(sl, all); len(unmet) > 0 {
				return fmt.Errorf("%w: %s waits on %s", domain.ErrDepsNotMet, sl.ID, strings.Join(unmet, ", "))
			}
		}
		if hasActiveOtherLease(sl, owner, nowUTC) {
			return fmt.Errorf("%w: held by %s until %s", domain.ErrAlreadyClaimed, sl.Owner, sl.LeaseExpiresAt.Format(time.RFC3339))
		}
		updated, err = applyClaimTx(ctx, tx, sl, owner, ttl, nowUTC)
		return err
	})
	return updated, err
}

func applyClaimTx(ctx context.Context, tx sqlRunner, sl domain.Slice, owner string, ttl time.Duration, nowUTC time.Time) (domain.Slice, error) {
	nextState := sl.State
	if sl.State == domain.StateSpec || sl.State == domain.StateLocked || sl.State == domain.StateReadyForHuman {
		nextState = domain.StateClaimed
	}
	exp := nowUTC.Add(ttl)
	sl.Owner = owner
	sl.LeaseExpiresAt = &exp
	sl.Attempt++
	sl.State = nextState
	sl.BlockReason = ""
	sl.UpdatedAt = nowUTC

	const upd = `UPDATE slices SET owner = ?, lease_expires_at = ?, attempt = ?, state = ?, block_reason = '', updated_at = ? WHERE id = ?`
	if _, err := tx.ExecContext(ctx, upd, sl.Owner, formatTime(exp), sl.Attempt, string(sl.State), formatTime(sl.UpdatedAt), sl.ID); err != nil {
		return domain.Slice{}, fmt.Errorf("update claim: %w", err)
	}
	return sl, nil
}

// ClaimNextSlice atomically claims the oldest ready slice (matching optional repo) whose dependencies are all merged.
func (s *Store) ClaimNextSlice(ctx context.Context, repo, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	return s.ClaimNextSliceWithKind(ctx, repo, "", owner, ttl, now)
}

// ClaimNextSliceWithKind atomically claims the oldest ready slice matching optional repo and optional kind.
func (s *Store) ClaimNextSliceWithKind(ctx context.Context, repo string, kind domain.SliceKind, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	if strings.TrimSpace(owner) == "" {
		return domain.Slice{}, fmt.Errorf("%w: owner is required", domain.ErrInvalidInput)
	}
	if ttl <= 0 {
		return domain.Slice{}, fmt.Errorf("%w: ttl must be positive", domain.ErrInvalidInput)
	}
	kindFilter := domain.SliceKind("")
	if strings.TrimSpace(string(kind)) != "" {
		norm, err := domain.NormalizeKind(kind)
		if err != nil {
			return domain.Slice{}, err
		}
		kindFilter = norm
	}
	repoFilter := strings.TrimSpace(repo)
	nowUTC := normalizeTime(now)
	var claimed domain.Slice

	err := s.withTx(ctx, func(tx sqlRunner) error {
		rows, err := tx.QueryContext(ctx, `SELECT `+sliceSelectCols+` FROM slices ORDER BY created_at ASC, id ASC`)
		if err != nil {
			return fmt.Errorf("list candidate slices: %w", err)
		}
		defer rows.Close()

		var ordered []domain.Slice
		all := make(map[string]domain.Slice)
		for rows.Next() {
			sl, err := scanSlice(rows)
			if err != nil {
				return fmt.Errorf("scan slice: %w", err)
			}
			ordered = append(ordered, sl)
			all[sl.ID] = sl
		}
		if err := rows.Err(); err != nil {
			return err
		}

		for _, sl := range ordered {
			if !isClaimNextCandidate(sl, repoFilter, kindFilter, owner, nowUTC, all) {
				continue
			}
			claimed, err = applyClaimTx(ctx, tx, sl, owner, ttl, nowUTC)
			return err
		}
		return domain.ErrNoReadySlice
	})
	return claimed, err
}

func isClaimNextCandidate(sl domain.Slice, repoFilter string, kindFilter domain.SliceKind, owner string, now time.Time, all map[string]domain.Slice) bool {
	if repoFilter != "" && sl.Repo != repoFilter {
		return false
	}
	if kindFilter != "" && sl.Kind != kindFilter {
		return false
	}
	if sl.State != domain.StateSpec && sl.State != domain.StateLocked && sl.State != domain.StateRed {
		return false
	}
	if hasActiveOtherLease(sl, owner, now) {
		return false
	}
	return len(domain.UnmetNeeds(sl, all)) == 0
}

// SetSliceNeeds updates the dependency IDs for a slice after validating no cycles or missing refs.
func (s *Store) SetSliceNeeds(ctx context.Context, id string, needs []string, now time.Time) (domain.Slice, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Slice{}, fmt.Errorf("%w: slice id is required", domain.ErrInvalidInput)
	}
	cleaned := domain.NormalizeStringList(needs)
	needsJSON, err := marshalStringSlice(cleaned)
	if err != nil {
		return domain.Slice{}, err
	}
	nowUTC := normalizeTime(now)
	var updated domain.Slice

	err = s.withTx(ctx, func(tx sqlRunner) error {
		all, err := loadSliceMapTx(ctx, tx)
		if err != nil {
			return err
		}
		sl, ok := all[id]
		if !ok {
			return fmt.Errorf("%w: slice %s", domain.ErrNotFound, id)
		}
		if sl.State == domain.StateMerged {
			return fmt.Errorf("%w: cannot modify dependencies of merged slice %s", domain.ErrInvalidTransition, id)
		}
		if err := domain.ValidateNeeds(id, cleaned, all); err != nil {
			return err
		}
		sl.Needs = cleaned
		sl.UpdatedAt = nowUTC
		if _, err := tx.ExecContext(ctx, `UPDATE slices SET needs_json = ?, updated_at = ? WHERE id = ?`, needsJSON, formatTime(nowUTC), id); err != nil {
			return fmt.Errorf("update slice needs: %w", err)
		}
		updated = sl
		return nil
	})
	return updated, err
}

// BlockSlice releases any active lease on id, records block_reason, and moves the slice to ready_for_human.
func (s *Store) BlockSlice(ctx context.Context, id, owner, reason string, now time.Time) (domain.Slice, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Slice{}, fmt.Errorf("%w: slice id is required", domain.ErrInvalidInput)
	}
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return domain.Slice{}, fmt.Errorf("%w: block reason is required", domain.ErrInvalidInput)
	}
	nowUTC := normalizeTime(now)
	var updated domain.Slice

	err := s.withTx(ctx, func(tx sqlRunner) error {
		sl, err := getSliceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if !domain.CanBlockFrom(sl.State) {
			return fmt.Errorf("%w: cannot block slice in state %s", domain.ErrInvalidTransition, sl.State)
		}
		if hasActiveLease(sl, nowUTC) && (strings.TrimSpace(owner) == "" || sl.Owner != owner) {
			return fmt.Errorf("%w: held by %s", domain.ErrNotLeaseOwner, sl.Owner)
		}
		sl.Owner = ""
		sl.LeaseExpiresAt = nil
		sl.State = domain.StateReadyForHuman
		sl.BlockReason = trimmedReason
		sl.UpdatedAt = nowUTC
		const upd = `UPDATE slices SET owner = '', lease_expires_at = NULL, state = ?, block_reason = ?, updated_at = ? WHERE id = ?`
		if _, err := tx.ExecContext(ctx, upd, string(sl.State), sl.BlockReason, formatTime(nowUTC), sl.ID); err != nil {
			return fmt.Errorf("block slice: %w", err)
		}
		updated = sl
		return nil
	})
	return updated, err
}

// RenewLease extends an active lease held by owner.
func (s *Store) RenewLease(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	if err := domain.ValidateClaim(id, owner, ttl); err != nil {
		return domain.Slice{}, err
	}
	nowUTC := normalizeTime(now)
	var updated domain.Slice

	err := s.withTx(ctx, func(tx sqlRunner) error {
		sl, err := getSliceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if !isActiveLeaseOwner(sl, owner, nowUTC) {
			return fmt.Errorf("%w: owner=%q", domain.ErrNotLeaseOwner, sl.Owner)
		}
		exp := nowUTC.Add(ttl)
		sl.LeaseExpiresAt = &exp
		sl.UpdatedAt = nowUTC

		const upd = `UPDATE slices SET lease_expires_at = ?, updated_at = ? WHERE id = ?`
		if _, err := tx.ExecContext(ctx, upd, formatTime(exp), formatTime(sl.UpdatedAt), sl.ID); err != nil {
			return fmt.Errorf("renew lease: %w", err)
		}
		updated = sl
		return nil
	})
	return updated, err
}

func validateSliceUpdate(next domain.SliceState, verdict domain.Verdict, risk domain.RiskLevel) error {
	if next == "" && risk == "" {
		return fmt.Errorf("%w: state or risk is required", domain.ErrInvalidInput)
	}
	if next != "" && !domain.ValidState(next) {
		return domain.UnknownStateError(next)
	}
	if verdict != "" && !domain.ValidVerdict(verdict) {
		return fmt.Errorf("%w: unknown verdict %q", domain.ErrInvalidInput, verdict)
	}
	if risk != "" && !domain.ValidRisk(risk) {
		return fmt.Errorf("%w: unknown risk %q", domain.ErrInvalidInput, risk)
	}
	return nil
}

// UpdateSliceState transitions a slice to next state and optionally records a verdict and merge risk.
// Merge risk is clamped to at least the deterministic floor implied by recorded run events.
func (s *Store) UpdateSliceState(ctx context.Context, id string, next domain.SliceState, verdict domain.Verdict, risk domain.RiskLevel, now time.Time) (domain.Slice, error) {
	if err := validateSliceUpdate(next, verdict, risk); err != nil {
		return domain.Slice{}, err
	}
	nowUTC := normalizeTime(now)
	var updated domain.Slice

	err := s.withTx(ctx, func(tx sqlRunner) error {
		sl, err := getSliceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		prevState := sl.State
		if next != "" {
			if err := validateTransitionGuards(ctx, tx, sl, next, nowUTC); err != nil {
				return err
			}
			sl.State = next
		}
		if verdict != "" {
			sl.LastVerdict = verdict
		}
		floor, err := sliceRiskFloorTx(ctx, tx, sl.ID)
		if err != nil {
			return err
		}
		candidate := sl.Risk
		if risk != "" {
			candidate = risk
		}
		sl.Risk = domain.MaxRisk(candidate, floor)
		if sl.State == domain.StateReadyForHuman || sl.State == domain.StateMerged {
			sl.LeaseExpiresAt = nil
		}
		if sl.State == domain.StateMerged || (prevState == domain.StateReadyForHuman && next != "" && next != domain.StateReadyForHuman) {
			sl.BlockReason = ""
		}
		sl.UpdatedAt = nowUTC

		const upd = `UPDATE slices SET state = ?, lease_expires_at = ?, last_verdict = ?, risk = ?, block_reason = ?, updated_at = ? WHERE id = ?`
		if _, err := tx.ExecContext(ctx, upd, string(sl.State), formatOptTime(sl.LeaseExpiresAt), string(sl.LastVerdict), string(sl.Risk), sl.BlockReason, formatTime(sl.UpdatedAt), sl.ID); err != nil {
			return fmt.Errorf("update slice state: %w", err)
		}
		updated = sl
		return nil
	})
	return updated, err
}

func validateTransitionGuards(ctx context.Context, tx sqlRunner, sl domain.Slice, next domain.SliceState, nowUTC time.Time) error {
	if !domain.ValidTransition(sl.State, next) {
		return domain.InvalidTransitionError(sl.State, next)
	}
	if sl.State == domain.StateClaimed && sl.LeaseExpiresAt != nil && !sl.LeaseExpiresAt.After(nowUTC) && next != domain.StateRed && next != domain.StateSpec {
		return fmt.Errorf("%w: lease for %s expired at %s", domain.ErrNotLeaseOwner, sl.ID, sl.LeaseExpiresAt.Format(time.RFC3339))
	}
	if next == domain.StateMerged && len(sl.Needs) > 0 {
		all, err := loadSliceMapTx(ctx, tx)
		if err != nil {
			return err
		}
		if unmet := domain.UnmetNeeds(sl, all); len(unmet) > 0 {
			return fmt.Errorf("%w: %s waits on %s", domain.ErrDepsNotMet, sl.ID, strings.Join(unmet, ", "))
		}
	}
	return nil
}

func sliceRiskFloorTx(ctx context.Context, tx sqlRunner, sliceID string) (domain.RiskLevel, error) {
	rows, err := tx.QueryContext(ctx, `SELECT verdict, amendments, footprint_findings, req_diff_direction FROM run_events WHERE slice_id = ?`, sliceID)
	if err != nil {
		return domain.RiskLow, fmt.Errorf("query risk floor: %w", err)
	}
	defer rows.Close()

	floor := domain.RiskLow
	for rows.Next() {
		var (
			ev         domain.RunEvent
			verdictStr string
		)
		if err := rows.Scan(&verdictStr, &ev.Amendments, &ev.FootprintFindings, &ev.ReqDiffDirection); err != nil {
			return domain.RiskLow, fmt.Errorf("scan risk floor: %w", err)
		}
		ev.Verdict = domain.Verdict(verdictStr)
		floor = domain.MaxRisk(floor, domain.RunRiskFloor(ev))
	}
	return floor, rows.Err()
}

// RecordRun appends a run telemetry event for an existing slice and enforces the deterministic risk floor.
func (s *Store) RecordRun(ctx context.Context, ev domain.RunEvent) (domain.RunEvent, error) {
	if err := domain.ValidateRunEvent(ev); err != nil {
		return domain.RunEvent{}, err
	}
	cleanedEvidence, err := domain.ValidateEvidence(ev.Evidence)
	if err != nil {
		return domain.RunEvent{}, err
	}
	ev.Evidence = cleanedEvidence
	ev.Actor = strings.TrimSpace(ev.Actor)
	ev.CreatedAt = normalizeTime(ev.CreatedAt)
	evidenceJSON, err := marshalStringSlice(ev.Evidence)
	if err != nil {
		return domain.RunEvent{}, err
	}

	err = s.withTx(ctx, func(tx sqlRunner) error {
		sl, err := getSliceTx(ctx, tx, ev.SliceID)
		if err != nil {
			return err
		}
		const ins = `
			INSERT INTO run_events (slice_id, harness, actor, model, phase, verdict, duration_sec, tokens_in, tokens_out, cost_usd, amendments, footprint_findings, req_diff_direction, notes, evidence_json, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		res, err := tx.ExecContext(ctx, ins,
			ev.SliceID, ev.Harness, ev.Actor, ev.Model, ev.Phase, string(ev.Verdict),
			ev.DurationSec, ev.TokensIn, ev.TokensOut, ev.CostUSD,
			ev.Amendments, ev.FootprintFindings, ev.ReqDiffDirection,
			ev.Notes, evidenceJSON, formatTime(ev.CreatedAt),
		)
		if err != nil {
			return fmt.Errorf("insert run event: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("last insert id: %w", err)
		}
		ev.ID = id

		newRisk := domain.MaxRisk(sl.Risk, domain.RunRiskFloor(ev))
		if newRisk != sl.Risk {
			if _, err := tx.ExecContext(ctx, `UPDATE slices SET risk = ?, updated_at = ? WHERE id = ?`, string(newRisk), formatTime(ev.CreatedAt), sl.ID); err != nil {
				return fmt.Errorf("raise slice risk: %w", err)
			}
		}
		return nil
	})
	return ev, err
}

// ListRuns returns recorded run events, optionally filtered by sliceID.
func (s *Store) ListRuns(ctx context.Context, sliceID string, limit int) ([]domain.RunEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, slice_id, harness, actor, model, phase, verdict, duration_sec, tokens_in, tokens_out, cost_usd, amendments, footprint_findings, req_diff_direction, notes, evidence_json, created_at
		FROM run_events`
	var args []any
	if strings.TrimSpace(sliceID) != "" {
		query += " WHERE slice_id = ?"
		args = append(args, sliceID)
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()

	var out []domain.RunEvent
	for rows.Next() {
		ev, err := scanRunEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan run event: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// QueryRuns returns recorded run events matching optional filters with deterministic ordering and pagination.
func (s *Store) QueryRuns(ctx context.Context, filter domain.RunFilter) ([]domain.RunEvent, error) {
	f, err := domain.NormalizeRunFilter(filter)
	if err != nil {
		return nil, err
	}
	query, args := buildRunQuery(f)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query runs: %w", err)
	}
	defer rows.Close()

	var out []domain.RunEvent
	for rows.Next() {
		ev, err := scanRunEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan run event: %w", err)
		}
		if f.Since != nil && !ev.CreatedAt.After(*f.Since) {
			continue
		}
		out = append(out, ev)
		if len(out) >= f.Limit {
			break
		}
	}
	return out, rows.Err()
}

func buildRunQuery(f domain.RunFilter) (string, []any) {
	query := `
		SELECT r.id, r.slice_id, r.harness, r.actor, r.model, r.phase, r.verdict, r.duration_sec, r.tokens_in, r.tokens_out, r.cost_usd, r.amendments, r.footprint_findings, r.req_diff_direction, r.notes, r.evidence_json, r.created_at
		FROM run_events r`
	if f.Repo != "" {
		query += " JOIN slices s ON s.id = r.slice_id"
	}

	var clauses []string
	var args []any
	if f.Repo != "" {
		clauses = append(clauses, "s.repo = ?")
		args = append(args, f.Repo)
	}
	if f.SliceID != "" {
		clauses = append(clauses, "r.slice_id = ?")
		args = append(args, f.SliceID)
	}
	if f.Verdict != "" {
		clauses = append(clauses, "r.verdict = ?")
		args = append(args, string(f.Verdict))
	}
	if f.MinAmendments > 0 {
		clauses = append(clauses, "r.amendments >= ?")
		args = append(args, f.MinAmendments)
	}
	if f.MinFootprintFindings > 0 {
		clauses = append(clauses, "r.footprint_findings >= ?")
		args = append(args, f.MinFootprintFindings)
	}
	if f.Since != nil {
		// Coarse julianday pre-filter (~1.7s margin); exact UTC nanosecond check happens in Go.
		clauses = append(clauses, "julianday(r.created_at) >= julianday(?) - 0.00002")
		args = append(args, formatTime(*f.Since))
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	if f.Order == "asc" {
		query += " ORDER BY julianday(r.created_at) ASC, r.id ASC"
	} else {
		query += " ORDER BY julianday(r.created_at) DESC, r.id DESC"
	}
	if f.Since == nil {
		query += " LIMIT ?"
		args = append(args, f.Limit)
	}
	return query, args
}

// Stats returns aggregated slice, cycle time, spend, and run ledger counts.
func (s *Store) Stats(ctx context.Context) (domain.StatsSummary, error) {
	summary := domain.StatsSummary{ByState: make(map[domain.SliceState]int)}
	allSlices, err := s.ListSlices(ctx, "")
	if err != nil {
		return summary, fmt.Errorf("query slice stats: %w", err)
	}
	for _, sl := range allSlices {
		summary.ByState[sl.State]++
		summary.TotalSlices++
	}
	summary.CycleTime = domain.ComputeCycleTime(allSlices)

	const runQ = `
		SELECT COUNT(*),
			COALESCE(SUM(CASE WHEN verdict = 'GREEN' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN verdict = 'RED' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(amendments), 0),
			COALESCE(SUM(footprint_findings), 0),
			COALESCE(SUM(tokens_in), 0),
			COALESCE(SUM(tokens_out), 0),
			COALESCE(SUM(cost_usd), 0)
		FROM run_events`
	if err := s.db.QueryRowContext(ctx, runQ).Scan(
		&summary.TotalRuns, &summary.GreenRuns, &summary.RedRuns,
		&summary.TotalAmendments, &summary.TotalFindings,
		&summary.TotalTokensIn, &summary.TotalTokensOut, &summary.TotalCostUSD,
	); err != nil {
		return summary, fmt.Errorf("query run stats: %w", err)
	}
	if summary.CycleTime.MergedCount > 0 {
		merged := float64(summary.CycleTime.MergedCount)
		summary.AvgCostPerMergedUSD = summary.TotalCostUSD / merged
		summary.AvgTokensPerMerged = float64(summary.TotalTokensIn+summary.TotalTokensOut) / merged
	}
	runs, err := s.ListRuns(ctx, "", 10000)
	if err != nil {
		return summary, fmt.Errorf("query run breakdowns: %w", err)
	}
	summary.ByModel = domain.BuildTelemetryBreakdown(runs, func(ev domain.RunEvent) string { return ev.Model })
	summary.ByHarness = domain.BuildTelemetryBreakdown(runs, func(ev domain.RunEvent) string { return ev.Harness })
	summary.Pulse = domain.ComputeFactoryPulse(allSlices, runs, time.Now().UTC())
	return summary, nil
}

func (s *Store) withTx(ctx context.Context, fn func(sqlRunner) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn: %w", err)
	}
	defer conn.Close()

	if err := beginImmediate(ctx, conn); err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	if err := fn(conn); err != nil {
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func beginImmediate(ctx context.Context, conn *sql.Conn) error {
	const maxRetries = 20
	for attempt := 0; attempt < maxRetries; attempt++ {
		_, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE")
		if err == nil {
			return nil
		}
		if !isSQLiteBusy(err) || attempt == maxRetries-1 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 5 * time.Millisecond):
		}
	}
	return nil
}

func isSQLiteBusy(err error) bool {
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "DATABASE IS LOCKED")
}

func hasActiveLease(sl domain.Slice, now time.Time) bool {
	return sl.Owner != "" && sl.LeaseExpiresAt != nil && sl.LeaseExpiresAt.After(now)
}

func hasActiveOtherLease(sl domain.Slice, owner string, now time.Time) bool {
	if sl.Owner == "" || sl.Owner == owner || sl.LeaseExpiresAt == nil {
		return false
	}
	return sl.LeaseExpiresAt.After(now)
}

func isActiveLeaseOwner(sl domain.Slice, owner string, now time.Time) bool {
	if sl.Owner == "" || sl.Owner != owner || sl.LeaseExpiresAt == nil {
		return false
	}
	return sl.LeaseExpiresAt.After(now)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSlice(sc scanner) (domain.Slice, error) {
	var (
		sl         domain.Slice
		kindStr    string
		claimsJSON string
		needsJSON  string
		stateStr   string
		verdictStr string
		riskStr    string
		leaseStr   sql.NullString
		createdStr string
		updatedStr string
	)
	err := sc.Scan(
		&sl.ID, &sl.Repo, &sl.Title, &kindStr, &claimsJSON, &needsJSON, &sl.IntentLock, &sl.Branch,
		&stateStr, &sl.Owner, &leaseStr, &sl.Attempt, &verdictStr, &riskStr, &sl.BlockReason, &createdStr, &updatedStr,
	)
	if err != nil {
		return domain.Slice{}, err
	}
	if normKind, kerr := domain.NormalizeKind(domain.SliceKind(kindStr)); kerr == nil {
		sl.Kind = normKind
	} else {
		sl.Kind = domain.KindFeature
	}
	sl.State = domain.SliceState(stateStr)
	sl.LastVerdict = domain.Verdict(verdictStr)
	sl.Risk = domain.NormalizeRisk(domain.RiskLevel(riskStr))
	if err := json.Unmarshal([]byte(claimsJSON), &sl.Claims); err != nil {
		return domain.Slice{}, fmt.Errorf("decode claims: %w", err)
	}
	if err := json.Unmarshal([]byte(needsJSON), &sl.Needs); err != nil {
		return domain.Slice{}, fmt.Errorf("decode needs: %w", err)
	}
	if len(sl.Needs) == 0 {
		sl.Needs = nil
	}
	if leaseStr.Valid && leaseStr.String != "" {
		t, err := time.Parse(time.RFC3339Nano, leaseStr.String)
		if err != nil {
			return domain.Slice{}, fmt.Errorf("parse lease_expires_at: %w", err)
		}
		sl.LeaseExpiresAt = &t
	}
	if sl.CreatedAt, err = time.Parse(time.RFC3339Nano, createdStr); err != nil {
		return domain.Slice{}, fmt.Errorf("parse created_at: %w", err)
	}
	if sl.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedStr); err != nil {
		return domain.Slice{}, fmt.Errorf("parse updated_at: %w", err)
	}
	return sl, nil
}

func scanRunEvent(sc scanner) (domain.RunEvent, error) {
	var (
		ev           domain.RunEvent
		verdictStr   string
		evidenceJSON string
		createdStr   string
	)
	err := sc.Scan(
		&ev.ID, &ev.SliceID, &ev.Harness, &ev.Actor, &ev.Model, &ev.Phase, &verdictStr,
		&ev.DurationSec, &ev.TokensIn, &ev.TokensOut, &ev.CostUSD,
		&ev.Amendments, &ev.FootprintFindings, &ev.ReqDiffDirection,
		&ev.Notes, &evidenceJSON, &createdStr,
	)
	if err != nil {
		return domain.RunEvent{}, err
	}
	ev.Verdict = domain.Verdict(verdictStr)
	if err := json.Unmarshal([]byte(evidenceJSON), &ev.Evidence); err != nil {
		return domain.RunEvent{}, fmt.Errorf("decode evidence: %w", err)
	}
	if len(ev.Evidence) == 0 {
		ev.Evidence = nil
	}
	ev.CreatedAt, err = time.Parse(time.RFC3339Nano, createdStr)
	if err != nil {
		return domain.RunEvent{}, fmt.Errorf("parse created_at: %w", err)
	}
	return ev, nil
}

func marshalStringSlice(items []string) (string, error) {
	if items == nil {
		items = []string{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("marshal string slice: %w", err)
	}
	return string(b), nil
}

func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func formatOptTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTime(*t), Valid: true}
}
