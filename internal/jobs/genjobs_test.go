package jobs

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/store"
	"vidgen-web/internal/subtitles"
	"vidgen-web/internal/timeline"
)

func timelineAt(ticks int64, ts int32) timeline.Time { return timeline.At(ticks, ts) }

// sineWAV синтезирует синусоиду (для mock TTS — настоящий звук для склейки).
func sineWAV(t *testing.T, secs float64) []byte {
	t.Helper()
	rate := 24000
	n := int(float64(rate) * secs)
	pcm := make([]byte, n*2)
	for i := range n {
		v := int16(math.Sin(float64(i)/float64(rate)*440*2*math.Pi) * 20000)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	buf := []byte("RIFF")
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
	return append(append(buf, hdr...), pcm...)
}

var png1px = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
	0x0c, 0x49, 0x44, 0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xff, 0xff, 0x3f,
	0x00, 0x05, 0xfe, 0x02, 0xfe, 0xdc, 0xcc, 0x59, 0xe7, 0x00, 0x00, 0x00,
	0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

// mockOpenAI поднимает openAI-совместимый mock: речь (wav), картинки (png), STT.
func mockOpenAI(t *testing.T, wav []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	})
	mux.HandleFunc("/images/generations", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"b64_json":"` + b64(png1px) + `"}]}`))
	})
	mux.HandleFunc("/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"text":"hello world foo bar","words":[{"word":"hello","start":0,"end":0.5},{"word":"world","start":0.5,"end":1},{"word":"foo","start":2,"end":2.5},{"word":"bar","start":2.5,"end":3}]}`))
	})
	return httptest.NewServer(mux)
}

func b64(b []byte) string {
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var s strings.Builder
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		if rem > 3 {
			rem = 3
		}
		for j := 0; j < rem; j++ {
			n |= uint32(b[i+j]) << (16 - 8*j)
		}
		for j := 0; j < 4; j++ {
			if j <= rem {
				s.WriteByte(abc[(n>>uint(18-6*j))&63])
			} else {
				s.WriteByte('=')
			}
		}
	}
	return s.String()
}

func testGenDeps(t *testing.T, srvURL string) (GenDeps, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	keys := providers.NewMemKeyring()
	for _, kind := range []string{store.ProvSpeech, store.ProvImage, store.ProvTranscription} {
		id := "mock-" + kind
		if err := st.CreateRecord(&store.ProviderRecord{ID: id, Name: "mock",
			BaseURL: srvURL, Kind: kind, Dialect: store.DialectOpenAI,
			Models: []string{"m"}, PriceUnit: store.UnitChars, Price: 1,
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
		return projects.MediaInfo{Kind: a.Kind,
			Dur:    timelineAt(a.DurTicks, a.DurTimescale),
			HasDur: a.Kind != "image"}, true
	}
	return GenDeps{Store: st, Registry: reg, Projects: svc,
		Importer:   &media.Importer{DerivedDir: filepath.Join(dir, "derived")},
		DerivedDir: filepath.Join(dir, "derived")}, st
}

func runHandler(t *testing.T, h Handler, params map[string]any) (string, float64) {
	t.Helper()
	raw, _ := json.Marshal(params)
	ctx := context.Background()
	jc := &Ctx{Job: &store.Job{ID: "j1", Kind: "test", Params: string(raw)},
		Log: slog.Default(), TmpDir: t.TempDir(), hub: NewHub()}
	jc.ctx = ctx
	// store_ nil: Progress/Cancelled упадут — подменить безопасными:
	// Progress дёргает store_.TouchProgress; Cancelled — CancelRequested.
	// Для теста создадим in-memory store.
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "j.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	jc.Store, jc.store_ = st, st
	res, cost, err := h(context.Background(), jc)
	if err != nil {
		t.Fatalf("handler: %s", err)
	}
	return res, cost
}

func TestVoiceoverText(t *testing.T) {
	wav := sineWAV(t, 0.5)
	srv := mockOpenAI(t, wav)
	defer srv.Close()
	deps, _ := testGenDeps(t, srv.URL)
	res, cost := runHandler(t, NewVoiceoverHandler(deps), map[string]any{
		"mode": "text", "text": "Привет! Как дела? Хорошо.", "lang": "ru", "voice": "v",
	})
	var v map[string]any
	_ = json.Unmarshal([]byte(res), &v)
	if v["assetId"] == nil || v["chunks"] == nil {
		t.Fatalf("result: %s", res)
	}
	if cost <= 0 {
		t.Fatalf("cost=%g", cost)
	}
	// Повтор — из кэша (цена 0).
	_, cost2 := runHandler(t, NewVoiceoverHandler(deps), map[string]any{
		"mode": "text", "text": "Привет! Как дела? Хорошо.", "lang": "ru", "voice": "v",
	})
	if cost2 != 0 {
		t.Fatalf("cache cost=%g", cost2)
	}
	// Склейка — валидный mp3.
	assetID := v["assetId"].(string)
	a, err := deps.Store.GetAsset(assetID)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(a.Path)
	if err != nil || st.Size() < 1000 {
		t.Fatalf("asset: %v", err)
	}
}

func TestVoiceoverCues(t *testing.T) {
	wav := sineWAV(t, 0.5)
	srv := mockOpenAI(t, wav)
	defer srv.Close()
	deps, _ := testGenDeps(t, srv.URL)
	o, err := deps.Projects.Create("v", 640, 480, 30)
	if err != nil {
		t.Fatal(err)
	}
	seq := o.Doc.Sequences[0].ID
	subTr := o.Doc.Sequences[0].Tracks[2].ID
	audTr := o.Doc.Sequences[0].Tracks[1].ID
	_, err = deps.Projects.ApplyCommand(o.ID, "subtitle.import", map[string]any{
		"sequenceId": seq, "trackId": subTr, "mode": "insert",
		"segments": []any{
			map[string]any{"startTicks": float64(0), "durTicks": float64(120000), "text": "Раз два"},
			map[string]any{"startTicks": float64(120000), "durTicks": float64(120000), "text": "Три четыре"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	o2, _ := deps.Projects.Get(o.ID)
	var cueIDs []string
	for _, c := range o2.Doc.Sequences[0].Tracks[2].Clips {
		cueIDs = append(cueIDs, c.ID)
	}
	res, _ := runHandler(t, NewVoiceoverHandler(deps), map[string]any{
		"mode": "cues", "projectId": o.ID, "seqId": seq,
		"cueIds": cueIDs, "trackId": audTr, "lang": "ru", "voice": "v",
	})
	var v map[string]any
	_ = json.Unmarshal([]byte(res), &v)
	if items, _ := v["items"].([]any); len(items) != 2 {
		t.Fatalf("items: %s", res)
	}
	o3, _ := deps.Projects.Get(o.ID)
	if len(o3.Doc.Sequences[0].Tracks[1].Clips) != 2 {
		t.Fatal("клипы не вставились")
	}
}

func TestImageGen(t *testing.T) {
	srv := mockOpenAI(t, sineWAV(t, 0.1))
	defer srv.Close()
	deps, _ := testGenDeps(t, srv.URL)
	res, _ := runHandler(t, NewImageHandler(deps), map[string]any{
		"prompt": "a cat", "width": 512, "height": 512,
	})
	var v map[string]any
	_ = json.Unmarshal([]byte(res), &v)
	if v["assetId"] == nil {
		t.Fatalf("result: %s", res)
	}
	a, err := deps.Store.GetAsset(v["assetId"].(string))
	if err != nil || a.Kind != "image" {
		t.Fatalf("asset: %+v %v", a, err)
	}
}

func TestTranscribe(t *testing.T) {
	srv := mockOpenAI(t, sineWAV(t, 0.1))
	defer srv.Close()
	deps, st := testGenDeps(t, srv.URL)
	// Зарегистрировать аудио-ассет.
	dir := t.TempDir()
	path := filepath.Join(dir, "a.wav")
	if err := os.WriteFile(path, sineWAV(t, 3), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, _, err := deps.Importer.Import(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	assetID, _, err := st.UpsertAsset(asset)
	if err != nil {
		t.Fatal(err)
	}
	o, err := deps.Projects.Create("s", 640, 480, 30)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := runHandler(t, NewTranscribeHandler(deps), map[string]any{
		"assetId": assetID, "projectId": o.ID,
	})
	var v map[string]any
	_ = json.Unmarshal([]byte(res), &v)
	if v["imported"] == nil {
		t.Fatalf("result: %s", res)
	}
	o2, _ := deps.Projects.Get(o.ID)
	n := len(o2.Doc.Sequences[0].Tracks[2].Clips)
	if n != 2 { // разрыв 1с между парами слов
		t.Fatalf("реплик %d", n)
	}
}

func TestVoiceoverTurns(t *testing.T) {
	wav := sineWAV(t, 0.5)
	var mu sync.Mutex
	var voices []string
	mux := http.NewServeMux()
	mux.HandleFunc("/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		voices = append(voices, b["voice"].(string))
		mu.Unlock()
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	deps, _ := testGenDeps(t, srv.URL)
	res, _ := runHandler(t, NewVoiceoverHandler(deps), map[string]any{
		"mode": "text", "lang": "ru", "voice": "main",
		"turns": []any{
			map[string]any{"text": "Первая.", "voice": "v1"},
			map[string]any{"text": "Вторая."},
		},
	})
	var v map[string]any
	_ = json.Unmarshal([]byte(res), &v)
	if v["turns"] != float64(2) || v["assetId"] == nil {
		t.Fatalf("result: %s", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(voices) != 2 || voices[0] != "v1" || voices[1] != "main" {
		t.Fatalf("voices=%v", voices)
	}
}

func TestCuesForClips(t *testing.T) {
	// Файл: «hello world» 0–1с, «foo bar» 2–3с.
	words := []subtitles.Word{
		{Text: "hello", Start: 0, End: 0.5}, {Text: "world", Start: 0.5, End: 1},
		{Text: "foo", Start: 2, End: 2.5}, {Text: "bar", Start: 2.5, End: 3},
	}
	// Клип стоит на 10с и обрезан: звучит файл с 2-й секунды.
	got := cuesForClips(words, "", 20, []clipWindow{
		{StartTicks: 600_000, DurTicks: 60_000, SourceInTicks: 120_000, Speed: "1/1"},
	})
	if len(got) != 1 || got[0].text != "foo bar" || got[0].start != 600_000 || got[0].dur != 60_000 {
		t.Fatalf("обрезанный клип: %+v", got)
	}
	// Скорость 2×: секунда файла — полсекунды таймлайна (пауза 1с сжалась
	// до 0.5с и реплику уже не рвёт).
	got = cuesForClips(words, "", 20, []clipWindow{
		{StartTicks: 0, DurTicks: 120_000, SourceInTicks: 0, Speed: "2/1"},
	})
	if len(got) != 1 || got[0].text != "hello world foo bar" || got[0].start != 0 || got[0].dur != 90_000 {
		t.Fatalf("скорость 2×: %+v", got)
	}
	// Разрезанный клип: каждая половина получает свои слова, без наложений.
	got = cuesForClips(words, "", 20, []clipWindow{
		{StartTicks: 0, DurTicks: 90_000, SourceInTicks: 0, Speed: "1/1"},
		{StartTicks: 300_000, DurTicks: 90_000, SourceInTicks: 90_000, Speed: "1/1"},
	})
	if len(got) != 2 || got[0].text != "hello world" || got[1].text != "foo bar" || got[1].start != 330_000 {
		t.Fatalf("разрезанный клип: %+v", got)
	}
	// Без пословных таймингов — приблизительная реплика на окно.
	got = cuesForClips(nil, "текст", 20, []clipWindow{{StartTicks: 60_000, DurTicks: 120_000}})
	if len(got) != 1 || !got[0].approx || got[0].start != 60_000 || got[0].dur != 120_000 {
		t.Fatalf("без слов: %+v", got)
	}
}

// Повторное распознавание клипа заменяет реплики в его окне, а не раздвигает.
func TestTranscribeClipsReplace(t *testing.T) {
	srv := mockOpenAI(t, sineWAV(t, 0.1))
	defer srv.Close()
	deps, st := testGenDeps(t, srv.URL)
	path := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(path, sineWAV(t, 3), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, _, err := deps.Importer.Import(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	assetID, _, err := st.UpsertAsset(asset)
	if err != nil {
		t.Fatal(err)
	}
	o, err := deps.Projects.Create("s", 640, 480, 30)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{
		"assetId": assetID, "projectId": o.ID, "language": "hy",
		"clips": []any{map[string]any{"startTicks": 300_000, "durTicks": 180_000, "sourceInTicks": 0, "speed": "1/1"}},
	}
	for range 2 {
		runHandler(t, NewTranscribeHandler(deps), params)
	}
	o2, _ := deps.Projects.Get(o.ID)
	cl := o2.Doc.Sequences[0].Tracks[2].Clips
	if len(cl) != 2 || cl[0].Range.Start.Ticks != 300_000 || cl[1].Range.Start.Ticks != 420_000 {
		t.Fatalf("реплики после повтора: %+v", cl)
	}
}
