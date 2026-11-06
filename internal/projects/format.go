package projects

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Раскладка пакета Название.vidgenproj (§3).
const (
	FileDocument = "document.json"
	FileMeta     = "meta.json"
	DirAssets    = "assets"
	DirRecipes   = "recipes"
	FileRecipes  = "recipes/recipes.jsonl"
	DirSources   = "sources"
	DirVersions  = "versions"
)

// Meta — meta.json пакета.
type Meta struct {
	FormatVersion int    `json:"formatVersion"`
	Name          string `json:"name"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
	AppVersion    string `json:"appVersion"`
}

// migrations — версионированные миграции vN → vN+1.
// На каждую миграцию — тест (WEB-TZ §3).
var migrations = map[int]func(json.RawMessage) (json.RawMessage, error){
	// v1 — базовая, миграций пока нет.
}

// MigrateToCurrent доводит сырой document.json до CurrentVersion.
func MigrateToCurrent(raw json.RawMessage, from int) (*Document, error) {
	cur := raw
	for v := from; v < CurrentVersion; v++ {
		m, ok := migrations[v]
		if !ok {
			return nil, fmt.Errorf("нет миграции формата v%d → v%d", v, v+1)
		}
		next, err := m(cur)
		if err != nil {
			return nil, fmt.Errorf("миграция v%d → v%d: %w", v, v+1, err)
		}
		cur = next
	}
	var d Document
	if err := json.Unmarshal(cur, &d); err != nil {
		return nil, fmt.Errorf("разобрать документ: %w", err)
	}
	return &d, nil
}

// EnsureLayout создаёт раскладку пакета.
func EnsureLayout(dir string) error {
	for _, d := range []string{
		dir,
		filepath.Join(dir, DirAssets, "media"),
		filepath.Join(dir, DirAssets, "audio"),
		filepath.Join(dir, DirAssets, "generated"),
		filepath.Join(dir, DirAssets, "subtitles"),
		filepath.Join(dir, DirRecipes),
		filepath.Join(dir, DirSources),
		filepath.Join(dir, DirVersions),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("создать %s: %w", d, err)
		}
	}
	return nil
}

// Save пишет документ атомарно: tmp → fsync → rename (§3).
func Save(dir string, doc *Document, meta *Meta) error {
	if err := EnsureLayout(dir); err != nil {
		return err
	}
	doc.Version = CurrentVersion
	if err := writeAtomic(filepath.Join(dir, FileDocument), doc); err != nil {
		return err
	}
	if meta != nil {
		meta.FormatVersion = CurrentVersion
		if err := writeAtomic(filepath.Join(dir, FileMeta), meta); err != nil {
			return err
		}
	}
	return nil
}

// Load читает пакет, применяя миграции при необходимости.
func Load(dir string) (*Document, *Meta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, FileDocument))
	if err != nil {
		return nil, nil, fmt.Errorf("прочитать документ: %w", err)
	}
	var probe struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, nil, fmt.Errorf("разобрать документ: %w", err)
	}
	if probe.Version < 1 || probe.Version > CurrentVersion {
		return nil, nil, fmt.Errorf("неподдерживаемая версия формата: v%d", probe.Version)
	}
	doc, err := MigrateToCurrent(raw, probe.Version)
	if err != nil {
		return nil, nil, err
	}
	doc.Normalize()
	var meta Meta
	if mb, err := os.ReadFile(filepath.Join(dir, FileMeta)); err == nil {
		_ = json.Unmarshal(mb, &meta)
	}
	return doc, &meta, nil
}

// writeAtomic — запись через временный файл с fsync и rename.
func writeAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
