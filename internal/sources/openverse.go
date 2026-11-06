package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// openverse — Openverse API (лицензионно чистые файлы).
type openverse struct{}

func init() { Register(openverse{}) }

// ID возвращает идентификатор.
func (openverse) ID() string { return "openverse" }

// Kinds возвращает виды.
func (openverse) Kinds() []string { return []string{"image"} }

// DefaultBase — публичный API.
func (openverse) DefaultBase() string { return "https://api.openverse.org" }

// Search ищет картинки (license: by, by-sa, by-nc, ... — как есть в API).
func (o openverse) Search(ctx context.Context, base, query, license string, limit int) ([]Hit, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := url.Values{"q": {query}, "page_size": {fmt.Sprint(limit)}}
	if license != "" {
		q.Set("license", license)
	}
	u := baseOr(o, base) + "/v1/images/?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Openverse недоступен: %w", err)
	}
	defer resp.Body.Close()
	if err := checkHTTP("Openverse", resp.StatusCode); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var v struct {
		Results []struct {
			Title     string `json:"title"`
			URL       string `json:"url"`
			Thumbnail string `json:"thumbnail"`
			Creator   string `json:"creator"`
			License   string `json:"license"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("неожиданный ответ Openverse")
	}
	var out []Hit
	for _, r := range v.Results {
		if r.URL == "" {
			continue
		}
		out = append(out, Hit{Title: r.Title, URL: r.URL, ThumbURL: r.Thumbnail,
			Author: r.Creator, License: r.License, Source: "openverse",
			Width: r.Width, Height: r.Height})
	}
	return out, nil
}
