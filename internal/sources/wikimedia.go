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

// wikimedia — Wikimedia Commons API.
type wikimedia struct{}

func init() { Register(wikimedia{}) }

// ID возвращает идентификатор.
func (wikimedia) ID() string { return "wikimedia" }

// Kinds возвращает виды.
func (wikimedia) Kinds() []string { return []string{"image"} }

// DefaultBase — API Викисклада.
func (wikimedia) DefaultBase() string { return "https://commons.wikimedia.org" }

// Search ищет файлы.
func (wmc wikimedia) Search(ctx context.Context, base, query, _ string, limit int) ([]Hit, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := url.Values{
		"action":       {"query"},
		"format":       {"json"},
		"generator":    {"search"},
		"gsrsearch":    {query + " filetype:bitmap"},
		"gsrnamespace": {"6"},
		"gsrlimit":     {fmt.Sprint(limit)},
		"prop":         {"imageinfo"},
		"iiprop":       {"url|user|size|extmetadata"},
		"iilimit":      {"1"},
	}
	u := baseOr(wmc, base) + "/w/api.php?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "VidGenWeb/1.0 (media search)")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Commons недоступен: %w", err)
	}
	defer resp.Body.Close()
	if err := checkHTTP("Commons", resp.StatusCode); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var v struct {
		Query struct {
			Pages map[string]struct {
				Title     string `json:"title"`
				ImageInfo []struct {
					URL      string `json:"url"`
					ThumbURL string `json:"thumburl"`
					User     string `json:"user"`
					Width    int    `json:"width"`
					Height   int    `json:"height"`
					Meta     map[string]struct {
						Value any `json:"value"`
					} `json:"extmetadata"`
				} `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("неожиданный ответ Commons")
	}
	var out []Hit
	for _, p := range v.Query.Pages {
		if len(p.ImageInfo) == 0 || p.ImageInfo[0].URL == "" {
			continue
		}
		ii := p.ImageInfo[0]
		lic := ""
		if m, ok := ii.Meta["LicenseShortName"]; ok {
			if s, ok := m.Value.(string); ok {
				lic = stripTags(s)
			}
		}
		out = append(out, Hit{Title: p.Title, URL: ii.URL, ThumbURL: ii.ThumbURL,
			Author: ii.User, License: lic, Source: "wikimedia",
			Width: ii.Width, Height: ii.Height})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
