// Package sources — внешние источники (§15): поиск изображений и скачивание.
// Источник — декларативный плагин: новый файл + Register в init,
// правок общего кода не нужно.
package sources

import (
	"context"
	"fmt"
	"strings"
)

// Hit — найденный файл.
type Hit struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	ThumbURL string `json:"thumbUrl,omitempty"`
	Author   string `json:"author,omitempty"`
	License  string `json:"license,omitempty"`
	Source   string `json:"source"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// Plugin — источник.
type Plugin interface {
	// ID — стабильный идентификатор (searxng, openverse, wikimedia).
	ID() string
	// Kinds — виды: image (видео/аудио — через yt-dlp).
	Kinds() []string
	// DefaultBase — базовый URL по умолчанию.
	DefaultBase() string
	// Search ищет файлы (base "" — DefaultBase).
	Search(ctx context.Context, base, query, license string, limit int) ([]Hit, error)
}

var plugins = map[string]Plugin{}

// Register добавляет плагин (вызывать из init).
func Register(p Plugin) {
	plugins[p.ID()] = p
}

// Get возвращает плагин.
func Get(id string) (Plugin, bool) {
	p, ok := plugins[id]
	return p, ok
}

// List перечисляет плагины.
func List() []Plugin {
	var out []Plugin
	for _, p := range plugins {
		out = append(out, p)
	}
	return out
}

// baseOr выбирает базу.
func baseOr(p Plugin, base string) string {
	if base != "" {
		return strings.TrimSuffix(base, "/")
	}
	return p.DefaultBase()
}

// stripTags вырезает HTML-теги (метаданные Commons).
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// checkHTTP маппит статус в ошибку словами.
func checkHTTP(what string, status int) error {
	if status/100 == 2 {
		return nil
	}
	if status == 429 {
		return fmt.Errorf("%s: лимит запросов (429) — подождите", what)
	}
	return fmt.Errorf("%s: HTTP %d", what, status)
}
