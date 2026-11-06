// Package recipes — журнал рецептов (§14): чем и за сколько сделан ассет.
// Хранится в проекте: recipes/recipes.jsonl (append-only).
package recipes

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vidgen-web/internal/providers"
)

// Recipe — рецепт ассета.
type Recipe struct {
	ID          string              `json:"id"`
	AssetID     string              `json:"assetId,omitempty"`
	StepID      string              `json:"stepId,omitempty"`
	RunID       string              `json:"runId,omitempty"`
	Provider    string              `json:"provider,omitempty"`
	Model       string              `json:"model,omitempty"`
	Params      map[string]any      `json:"params,omitempty"`
	InputHash   string              `json:"inputHash,omitempty"`
	NormVersion int                 `json:"normVersion,omitempty"`
	DictHash    string              `json:"dictHash,omitempty"`
	Trail       []providers.Attempt `json:"trail,omitempty"`
	ParentID    string              `json:"parentId,omitempty"`
	Variant     int                 `json:"variant,omitempty"`
	Cost        float64             `json:"cost,omitempty"`
	CreatedAt   string              `json:"createdAt"`
}

// Append дописывает рецепт в журнал проекта.
func Append(projectDir string, r *Recipe) error {
	if r.ID == "" {
		return fmt.Errorf("рецепту нужен id")
	}
	if r.CreatedAt == "" {
		r.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	dir := filepath.Join(projectDir, "recipes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "recipes.jsonl"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = f.Write(append(raw, '\n'))
	return err
}

// List читает рецепты (assetID "" — все).
func List(projectDir, assetID string) ([]Recipe, error) {
	f, err := os.Open(filepath.Join(projectDir, "recipes", "recipes.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Recipe
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var r Recipe
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			continue
		}
		if assetID == "" || r.AssetID == assetID {
			out = append(out, r)
		}
	}
	return out, sc.Err()
}

// Report — отчёт «чем и за сколько сделан проект».
type Report struct {
	TotalCost float64            `json:"totalCost"`
	ByStep    map[string]float64 `json:"byStep"`
	Assets    int                `json:"assets"`
	Recipes   int                `json:"recipes"`
}

// Summarize считает отчёт по журналу.
func Summarize(projectDir string) (Report, error) {
	all, err := List(projectDir, "")
	if err != nil {
		return Report{}, err
	}
	rep := Report{ByStep: map[string]float64{}}
	assets := map[string]bool{}
	for _, r := range all {
		rep.TotalCost += r.Cost
		rep.ByStep[r.StepID] += r.Cost
		if r.AssetID != "" {
			assets[r.AssetID] = true
		}
	}
	rep.Assets = len(assets)
	rep.Recipes = len(all)
	return rep, nil
}
