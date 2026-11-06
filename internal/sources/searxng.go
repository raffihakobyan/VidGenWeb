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

// searxng — поиск через свой SearXNG (§15). Лицензий не отдаёт.
type searxng struct{}

func init() { Register(searxng{}) }

// ID возвращает идентификатор.
func (searxng) ID() string { return "searxng" }

// Kinds возвращает виды.
func (searxng) Kinds() []string { return []string{"image"} }

// DefaultBase — локальный SearXNG по умолчанию.
func (searxng) DefaultBase() string { return "http://127.0.0.1:8888" }

// Search ищет картинки.
func (s searxng) Search(ctx context.Context, base, query, _ string, limit int) ([]Hit, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	u := baseOr(s, base) + "/search?" + url.Values{
		"q":          {query},
		"format":     {"json"},
		"categories": {"images"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("SearXNG недоступен: %w", err)
	}
	defer resp.Body.Close()
	if err := checkHTTP("SearXNG", resp.StatusCode); err != nil {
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
			ImgSrc    string `json:"img_src"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("неожиданный ответ SearXNG")
	}
	var out []Hit
	for _, r := range v.Results {
		if len(out) >= limit {
			break
		}
		file := r.ImgSrc
		if file == "" {
			file = r.URL
		}
		if file == "" {
			continue
		}
		out = append(out, Hit{Title: r.Title, URL: file, ThumbURL: r.Thumbnail, Source: "searxng"})
	}
	return out, nil
}
