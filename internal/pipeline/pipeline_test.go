package pipeline

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/store"
)

func sineWAV(secs float64) []byte {
	rate := 24000
	n := int(float64(rate) * secs)
	pcm := make([]byte, n*2)
	for i := range n {
		v := int16(math.Sin(float64(i)/float64(rate)*440*2*math.Pi) * 20000)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	out := []byte("RIFF")
	hdr := make([]byte, 40)
	binary.LittleEndian.PutUint32(hdr[0:], uint32(36+len(pcm)))
	copy(hdr[4:], "WAVE")
	copy(hdr[8:], "fmt ")
	binary.LittleEndian.PutUint32(hdr[12:], 16)
	binary.LittleEndian.PutUint16(hdr[16:], 1)
	binary.LittleEndian.PutUint16(hdr[18:], 1)
	binary.LittleEndian.PutUint32(hdr[20:], uint32(rate))
	binary.LittleEndian.PutUint32(hdr[24:], uint32(rate*2))
	binary.LittleEndian.PutUint16(hdr[28:], 2)
	binary.LittleEndian.PutUint16(hdr[30:], 16)
	copy(hdr[32:], "data")
	binary.LittleEndian.PutUint32(hdr[36:], uint32(len(pcm)))
	return append(append(out, hdr...), pcm...)
}

var png1px = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
	0x0c, 0x49, 0x44, 0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xff, 0xff, 0x3f,
	0x00, 0x05, 0xfe, 0x02, 0xfe, 0xdc, 0xcc, 0x59, 0xe7, 0x00, 0x00, 0x00,
	0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

// mockServer: текст (по маркерам), речь (wav), картинки (png).
func mockServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		text := ""
		if msgs, ok := b["messages"].([]any); ok {
			for _, mm := range msgs {
				if m, ok := mm.(map[string]any); ok {
					if s, ok := m["content"].(string); ok {
						text += s + "\n"
					}
				}
			}
		}
		var out string
		switch {
		case strings.Contains(text, "fact-checker"):
			out = "OK | небо голубое\nFIX | 2+2=5 | 2+2=4 | арифметика"
		case strings.Contains(text, "into video scenes"):
			out = "SCENE: sunny meadow\nBees gather honey.\n---\nSCENE: beehive closeup\nHoney drips slowly."
		case strings.Contains(text, "image-generation prompts"):
			out = "ID: sc1\nSunny meadow, bees, cinematic\n---\nID: sc2\nBeehive macro, golden light"
		default:
			out = "TITLE: Bees\n\nBees gather honey. Honey drips slowly. 2+2=5."
		}
		w.Write([]byte(`{"choices":[{"message":{"content":` + quoteJSON(out) + `}}],"usage":{"prompt_tokens":10,"completion_tokens":20}}`))
	})
	mux.HandleFunc("/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		wav := sineWAV(1)
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	})
	mux.HandleFunc("/images/generations", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(png1px) + `"}]}`))
	})
	return httptest.NewServer(mux)
}

func quoteJSON(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

func testExecutor(t *testing.T, srvURL string) (*Executor, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	keys := providers.NewMemKeyring()
	for _, kind := range []string{store.ProvText, store.ProvImage, store.ProvSpeech} {
		id := "m-" + kind
		if err := st.CreateRecord(&store.ProviderRecord{ID: id, Name: "mock",
			BaseURL: srvURL, Kind: kind, Dialect: store.DialectOpenAI,
			Models: []string{"m"}, PriceUnit: store.UnitTokens, Price: 1,
			Enabled: true}); err != nil {
			t.Fatal(err)
		}
		_ = keys.Set(id, "K")
	}
	reg := providers.NewRegistry(st, keys, slog.Default())
	if err := reg.Refresh(); err != nil {
		t.Fatal(err)
	}
	svc := projects.NewService(filepath.Join(dir, "projects"), slog.Default())
	svc.Resolver = func(assetID string) (projects.MediaInfo, bool) {
		a, err := st.GetAsset(assetID)
		if err != nil {
			return projects.MediaInfo{}, false
		}
		return projects.MediaInfo{Kind: a.Kind, HasDur: a.Kind != "image"}, true
	}
	derived := filepath.Join(dir, "derived")
	im := &media.Importer{DerivedDir: derived}
	return NewExecutor(st, reg, svc, im, "", derived), st
}

func TestAutoFull(t *testing.T) {
	srv := mockServer()
	defer srv.Close()
	exec, st := testExecutor(t, srv.URL)
	run, err := st.CreateRun("run1", "auto", map[string]any{
		"topic": "bees", "lang": "en", "aspect": "9:16", "voice": "v",
	})
	if err != nil {
		t.Fatal(err)
	}
	noop := func(float64, string) {}
	logf := func(string, ...any) {}
	if err := exec.RunAuto(run.ID, t.TempDir(), func() bool { return false }, noop, logf); err != nil {
		t.Fatalf("auto: %s", err)
	}
	got, _ := st.GetRun(run.ID)
	if got.State != store.RunDone {
		t.Fatalf("state=%s", got.State)
	}
	pid, _ := got.Result["projectId"].(string)
	if pid == "" {
		t.Fatalf("нет проекта: %+v", got.Result)
	}
	// Проект собран: клипы на дорожках.
	po, err := exec.Projects.Open(pid)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, tr := range po.Doc.Sequences[0].Tracks {
		counts[string(tr.Kind)] += len(tr.Clips)
	}
	t.Logf("клипы: %+v цена: %v", counts, got.Result["cost"])
	if counts["video"] != 2 || counts["audio"] < 2 || counts["subtitle"] == 0 {
		t.Fatalf("клипы: %+v", counts)
	}
	// Рецепты записаны.
	entries, err := os.ReadDir(po.Dir + "/recipes")
	if err != nil || len(entries) == 0 {
		t.Fatalf("рецепты: %v", err)
	}
}

func TestAutoResumeCached(t *testing.T) {
	srv := mockServer()
	defer srv.Close()
	exec, st := testExecutor(t, srv.URL)
	run, _ := st.CreateRun("run2", "auto", map[string]any{"topic": "bees", "lang": "en"})
	noop := func(float64, string) {}
	logf := func(string, ...any) {}
	if err := exec.RunAuto(run.ID, t.TempDir(), func() bool { return false }, noop, logf); err != nil {
		t.Fatal(err)
	}
	// Второй прогон с той же темой — шаги из кэша (кроме сборки).
	run2, _ := st.CreateRun("run3", "auto", map[string]any{"topic": "bees", "lang": "en"})
	if err := exec.RunAuto(run2.ID, t.TempDir(), func() bool { return false }, noop, logf); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.GetSteps(run2.ID)
	cached := 0
	for _, r := range rows {
		if r.State == store.StepCached {
			cached++
		}
	}
	if cached < 5 {
		t.Fatalf("cached=%d", cached)
	}
}

func TestSkipAndFactfix(t *testing.T) {
	srv := mockServer()
	defer srv.Close()
	exec, st := testExecutor(t, srv.URL)
	run, _ := st.CreateRun("run4", "auto", map[string]any{
		"topic": "bees", "lang": "en",
		"steps": map[string]any{"music": map[string]any{"skip": true}},
	})
	noop := func(float64, string) {}
	logf := func(string, ...any) {}
	if err := exec.RunAuto(run.ID, t.TempDir(), func() bool { return false }, noop, logf); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.GetSteps(run.ID)
	byID := map[string]*store.StepRow{}
	for _, r := range rows {
		byID[r.StepID] = r
	}
	if byID["music"].State != store.StepSkipped {
		t.Fatalf("music=%s", byID["music"].State)
	}
	// Фактчек исправил 2+2=5.
	fact := byID["factcheck"].Output["checked_script"].(string)
	if !strings.Contains(fact, "2+2=4") {
		t.Fatalf("checked: %q", fact)
	}
}
