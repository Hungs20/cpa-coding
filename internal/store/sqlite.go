package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"cpadashboard/internal/pricing"
	_ "modernc.org/sqlite"
)

// Store manages SQLite persistence for request logs and model pricing rules.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) a SQLite database at dbPath, configures WAL mode,
// runs idempotent schema migrations, and seeds default pricing entries.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db directory: %w", err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single connection eliminates SQLITE_BUSY write contention in embedded mode.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := s.seedPricing(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("seed pricing: %w", err)
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	schema := `
CREATE TABLE IF NOT EXISTS request_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at TEXT NOT NULL,
	method TEXT NOT NULL,
	path TEXT NOT NULL,
	protocol TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT '',
	auth_id TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	api_key_masked TEXT NOT NULL DEFAULT '',
	status_code INTEGER NOT NULL,
	is_stream INTEGER NOT NULL DEFAULT 0,
	latency_ms INTEGER NOT NULL DEFAULT 0,
	ttft_ms INTEGER NOT NULL DEFAULT 0,
	input_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens INTEGER NOT NULL DEFAULT 0,
	cache_write_tokens INTEGER NOT NULL DEFAULT 0,
	reasoning_tokens INTEGER NOT NULL DEFAULT 0,
	total_tokens INTEGER NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0,
	cache_savings_usd REAL NOT NULL DEFAULT 0,
	request_headers TEXT NOT NULL DEFAULT '{}',
	request_body TEXT NOT NULL DEFAULT '',
	response_headers TEXT NOT NULL DEFAULT '{}',
	response_body TEXT NOT NULL DEFAULT '',
	response_text TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_request_logs_created_at ON request_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_request_logs_model ON request_logs(model);
CREATE INDEX IF NOT EXISTS idx_request_logs_status ON request_logs(status_code);
CREATE INDEX IF NOT EXISTS idx_request_logs_protocol ON request_logs(protocol);

CREATE TABLE IF NOT EXISTS model_pricing (
	model_pattern TEXT PRIMARY KEY,
	display_name TEXT NOT NULL DEFAULT '',
	provider TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'default',
	input_per_1m REAL NOT NULL DEFAULT 0,
	output_per_1m REAL NOT NULL DEFAULT 0,
	cache_read_per_1m REAL NOT NULL DEFAULT 0,
	cache_write_per_1m REAL NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS combo_routes (
	name TEXT PRIMARY KEY,
	description TEXT NOT NULL DEFAULT '',
	strategy TEXT NOT NULL DEFAULT 'priority',
	targets_json TEXT NOT NULL DEFAULT '[]',
	max_attempts INTEGER NOT NULL DEFAULT 3,
	retry_statuses_json TEXT NOT NULL DEFAULT '[403,429,500,502,503]',
	cooldown_seconds INTEGER NOT NULL DEFAULT 60,
	enabled INTEGER NOT NULL DEFAULT 1,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS removed_combo_routes (
	name TEXT PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS plugin_settings (
	key TEXT PRIMARY KEY,
	value_json TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`
	_, err := s.db.ExecContext(ctx, schema)
	if err != nil {
		return err
	}
	// Idempotent schema upgrades for existing databases.
	for _, alter := range []string{
		`ALTER TABLE request_logs ADD COLUMN provider TEXT NOT NULL DEFAULT '';`,
		`ALTER TABLE request_logs ADD COLUMN auth_id TEXT NOT NULL DEFAULT '';`,
		`ALTER TABLE model_pricing ADD COLUMN source TEXT NOT NULL DEFAULT 'default';`,
		`ALTER TABLE combo_routes ADD COLUMN description TEXT NOT NULL DEFAULT '';`,
		`ALTER TABLE combo_routes ADD COLUMN strategy TEXT NOT NULL DEFAULT 'priority';`,
		`ALTER TABLE combo_routes ADD COLUMN cooldown_seconds INTEGER NOT NULL DEFAULT 60;`,
	} {
		_, _ = s.db.ExecContext(ctx, alter)
	}
	return nil
}

func (s *Store) seedPricing(ctx context.Context) error {
	const q = `
INSERT OR IGNORE INTO model_pricing (
	model_pattern, display_name, provider, source, input_per_1m, output_per_1m, cache_read_per_1m, cache_write_per_1m, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	stmt, err := tx.PrepareContext(ctx, q)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range pricing.DefaultPricing() {
		src := p.Source
		if src == "" {
			src = "default"
		}
		if _, err := stmt.ExecContext(
			ctx,
			p.ModelPattern,
			p.DisplayName,
			p.Provider,
			src,
			p.InputPer1M,
			p.OutputPer1M,
			p.CacheReadPer1M,
			p.CacheWritePer1M,
			p.UpdatedAt,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}
