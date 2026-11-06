// Package store — SQLite: задачи, библиотека, настройки (§12, §5).
// Драйвер modernc.org/sqlite — чистый Go, без cgo.
package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Состояния задач (§12).
const (
	JobQueued      = "queued"
	JobRunning     = "running"
	JobPaused      = "paused"
	JobDone        = "done"
	JobFailed      = "failed"
	JobCancelled   = "cancelled"
	JobInterrupted = "interrupted" // шла в момент остановки сервера
)

// HistoryTTL — сколько хранится история задач (§12: 7 суток).
const HistoryTTL = 7 * 24 * time.Hour

const schema = `
CREATE TABLE IF NOT EXISTS jobs (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'queued',
	params TEXT NOT NULL DEFAULT '{}',
	progress REAL NOT NULL DEFAULT 0,
	message TEXT NOT NULL DEFAULT '',
	cost REAL NOT NULL DEFAULT 0,
	priority INTEGER NOT NULL DEFAULT 0,
	depends_on TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL DEFAULT '',
	log TEXT NOT NULL DEFAULT '',
	cancel_req INTEGER NOT NULL DEFAULT 0,
	attempts INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	started_at TEXT,
	finished_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_jobs_state ON jobs(state);
CREATE INDEX IF NOT EXISTS idx_jobs_kind ON jobs(kind);

CREATE TABLE IF NOT EXISTS library_assets (
	id TEXT PRIMARY KEY,
	path TEXT NOT NULL,
	sha256 TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL DEFAULT 'video',
	name TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	fps_num INTEGER NOT NULL DEFAULT 0,
	fps_den INTEGER NOT NULL DEFAULT 1,
	dur_ticks INTEGER NOT NULL DEFAULT 0,
	dur_timescale INTEGER NOT NULL DEFAULT 60000,
	sample_rate INTEGER NOT NULL DEFAULT 0,
	channels INTEGER NOT NULL DEFAULT 0,
	has_video INTEGER NOT NULL DEFAULT 0,
	has_audio INTEGER NOT NULL DEFAULT 0,
	proxy_path TEXT NOT NULL DEFAULT '',
	thumb_path TEXT NOT NULL DEFAULT '',
	wave_path TEXT NOT NULL DEFAULT '',
	missing INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT '',
	author TEXT NOT NULL DEFAULT '',
	license TEXT NOT NULL DEFAULT '',
	source_date TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_assets_kind ON library_assets(kind);

CREATE TABLE IF NOT EXISTS asset_tags (
	asset_id TEXT NOT NULL REFERENCES library_assets(id) ON DELETE CASCADE,
	tag TEXT NOT NULL,
	PRIMARY KEY (asset_id, tag)
);
CREATE INDEX IF NOT EXISTS idx_tags_tag ON asset_tags(tag);

CREATE TABLE IF NOT EXISTS kv (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
`

// Store — обёртка над *sql.DB.
type Store struct {
	DB *sql.DB
}

// Open открывает (и создаёт) базу, накатывает схему.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("открыть sqlite %s: %w", path, err)
	}
	db.SetMaxOpenConns(1) // SQLite: один писатель
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("включить WAL: %w", err)
	}
	// Без этого ON DELETE CASCADE в схеме не действует: теги удалённых
	// ассетов оставались в списке тегов. Соединение одно, прагма живёт с ним.
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("включить внешние ключи: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("накатить схему: %w", err)
	}
	if _, err := db.Exec(providerSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("накатить схему провайдеров: %w", err)
	}
	if _, err := db.Exec(dictSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("накатить схему словаря: %w", err)
	}
	if _, err := db.Exec(pipelineSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("накатить схему конвейера: %w", err)
	}
	if err := ensureColumns(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{DB: db}, nil
}

// extraColumns — колонки, добавленные после W0: для старых баз доклеиваем
// через ALTER TABLE (ошибка «duplicate column» означает «уже есть»).
var extraColumns = map[string][]string{
	"jobs": {
		"priority INTEGER NOT NULL DEFAULT 0",
		"depends_on TEXT NOT NULL DEFAULT ''",
		"result TEXT NOT NULL DEFAULT ''",
		"log TEXT NOT NULL DEFAULT ''",
		"cancel_req INTEGER NOT NULL DEFAULT 0",
		"attempts INTEGER NOT NULL DEFAULT 0",
		"started_at TEXT",
	},
	"library_assets": {
		"width INTEGER NOT NULL DEFAULT 0",
		"height INTEGER NOT NULL DEFAULT 0",
		"fps_num INTEGER NOT NULL DEFAULT 0",
		"fps_den INTEGER NOT NULL DEFAULT 1",
		"dur_ticks INTEGER NOT NULL DEFAULT 0",
		"dur_timescale INTEGER NOT NULL DEFAULT 60000",
		"sample_rate INTEGER NOT NULL DEFAULT 0",
		"channels INTEGER NOT NULL DEFAULT 0",
		"has_video INTEGER NOT NULL DEFAULT 0",
		"has_audio INTEGER NOT NULL DEFAULT 0",
		"proxy_path TEXT NOT NULL DEFAULT ''",
		"thumb_path TEXT NOT NULL DEFAULT ''",
		"wave_path TEXT NOT NULL DEFAULT ''",
		"missing INTEGER NOT NULL DEFAULT 0",
		"source TEXT NOT NULL DEFAULT ''",
		"author TEXT NOT NULL DEFAULT ''",
		"license TEXT NOT NULL DEFAULT ''",
		"source_date TEXT NOT NULL DEFAULT ''",
	},
	"provider_records": {
		"key_slot TEXT NOT NULL DEFAULT ''",
	},
}

func ensureColumns(db *sql.DB) error {
	for table, cols := range extraColumns {
		for _, c := range cols {
			_, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s", table, c))
			if err != nil && !strings.Contains(err.Error(), "duplicate column") {
				return fmt.Errorf("миграция %s: %w", table, err)
			}
		}
	}
	return nil
}

// Close закрывает базу.
func (s *Store) Close() error { return s.DB.Close() }

// MarkInterrupted помечает задачи, шлашие в момент остановки, как прерванные.
// Без автоперезапуска (§12). Возвращает число помеченных.
func (s *Store) MarkInterrupted() (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.Exec(
		`UPDATE jobs SET state=?, message=?, updated_at=?, finished_at=? WHERE state IN ('running','paused')`,
		JobInterrupted, "сервер был остановлен во время выполнения", now, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeHistory удаляет завершённые задачи старше HistoryTTL.
func (s *Store) PurgeHistory() (int64, error) {
	cutoff := time.Now().Add(-HistoryTTL).UTC().Format(time.RFC3339)
	res, err := s.DB.Exec(
		// COALESCE: у прерванных до этой версии finished_at пуст — без него
		// они не чистились бы никогда.
		`DELETE FROM jobs WHERE state IN ('done','failed','cancelled','interrupted')
			AND COALESCE(finished_at, updated_at) < ?`,
		cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetKV / GetKV — простые настройки.
func (s *Store) SetKV(key, value string) error {
	_, err := s.DB.Exec(`INSERT INTO kv (key, value) VALUES (?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// GetKV возвращает значение или "" если нет.
func (s *Store) GetKV(key string) (string, error) {
	var v string
	err := s.DB.QueryRow(`SELECT value FROM kv WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}
