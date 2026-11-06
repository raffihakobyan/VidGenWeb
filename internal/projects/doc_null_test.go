package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Пустые массивы уходят на фронт как [], а не null:
// фронт итерирует их без проверок, null ронял весь UI.
func TestEmptySlicesMarshalAsArrays(t *testing.T) {
	doc := NewDocument("id1", "тест", 1080, 1920, 30)
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, bad := range []string{`"clips":null`, `"tracks":null`, `"sequences":null`} {
		if strings.Contains(s, bad) {
			t.Fatalf("провод содержит %s: %s", bad, s)
		}
	}
}

// Проекты, записанные до фикса (clips:null), нормализуются при загрузке.
func TestLoadNormalizesLegacyNulls(t *testing.T) {
	dir := t.TempDir()
	raw := `{"version":1,"project":{"id":"legacy","name":"l","width":1080,"height":1920,"fps":30,"seed":0},` +
		`"sequences":[{"id":"seq-1","name":"s","tracks":[{"id":"v1","kind":"video","name":"V1","clips":null}]}]}`
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileDocument), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Sequences[0].Tracks[0].Clips == nil {
		t.Fatal("Clips остался nil после Load")
	}
	out, _ := json.Marshal(doc)
	if strings.Contains(string(out), `"clips":null`) {
		t.Fatalf("провод после Load содержит null: %s", out)
	}
}
