package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"vidgen-web/internal/store"
)

func testRec(dialect, base string) *store.ProviderRecord {
	return &store.ProviderRecord{ID: "r1", Name: "t", BaseURL: base,
		Kind: store.ProvText, Dialect: dialect, Models: []string{"m1"},
		PriceUnit: store.UnitTokens, Price: 1, PriceOut: 2, Currency: "USD",
		Enabled: true}
}

func TestOpenAIText(t *testing.T) {
	var gotAuth, gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		gotModel, _ = b["model"].(string)
		w.Write([]byte(`{"choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectOpenAI, srv.URL), "K", nil)
	res, err := p.GenerateText(context.Background(), TextRequest{Prompt: "yo"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "hi" || res.InputTokens != 10 || res.OutputTokens != 5 {
		t.Fatalf("%+v", res)
	}
	if gotAuth != "Bearer K" || gotModel != "m1" {
		t.Fatalf("auth=%q model=%q", gotAuth, gotModel)
	}
}

func TestOpenAIImageAndSpeech(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/images/generations"):
			w.Write([]byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString([]byte("PNGDATA")) + `"}]}`))
		case strings.HasSuffix(r.URL.Path, "/audio/speech"):
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write(bytes_Repeat("a", 200))
		}
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectOpenAI, srv.URL), "K", nil)
	img, err := p.GenerateImage(context.Background(), ImageRequest{Prompt: "cat"})
	if err != nil || string(img) != "PNGDATA" {
		t.Fatalf("img: %v", err)
	}
	aud, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi", Voice: "v"})
	if err != nil || len(aud) != 200 {
		t.Fatalf("aud: %v", err)
	}
}

func bytes_Repeat(s string, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = s[0]
	}
	return b
}

func TestOpenAITranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %s", err)
		}
		w.Write([]byte(`{"text":"hello world","words":[{"word":"hello","start":0,"end":0.5},{"word":"world","start":0.5,"end":1}]}`))
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectOpenAI, srv.URL), "K", nil)
	tr, err := p.Transcribe(context.Background(), TranscribeRequest{Audio: []byte("RIFF"), Filename: "a.wav"})
	if err != nil || tr.Text != "hello world" || len(tr.Words) != 2 {
		t.Fatalf("tr: %+v %v", tr, err)
	}
}

func TestGeminiTextAndKey(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("key")
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`))
	}))
	defer srv.Close()
	rec := testRec(store.DialectGemini, srv.URL)
	rec.AuthPrefix = "none"
	p, _ := ForRecord(rec, "GK", nil)
	res, err := p.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err != nil || res.Text != "ok" {
		t.Fatalf("%v %+v", err, res)
	}
	if gotKey != "GK" {
		t.Fatalf("key=%q", gotKey)
	}
}

func TestGeminiTTS_WAV(t *testing.T) {
	pcm := bytes_Repeat("x", 48000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{
			"content": map[string]any{"parts": []any{map[string]any{
				"inlineData": map[string]any{
					"data":     base64.StdEncoding.EncodeToString(pcm),
					"mimeType": "audio/L16;codec=pcm;rate=24000",
				}}}}}}})
	}))
	defer srv.Close()
	rec := testRec(store.DialectGemini, srv.URL)
	rec.AuthPrefix = "none"
	p, _ := ForRecord(rec, "GK", nil)
	aud, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi", Voice: "V"})
	if err != nil {
		t.Fatal(err)
	}
	if len(aud) != 48000+44 || string(aud[:4]) != "RIFF" {
		t.Fatalf("wav: %d байт", len(aud))
	}
}

func TestElevenHeaders(t *testing.T) {
	var gotKey, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath = r.Header.Get("xi-api-key"), r.URL.Path
		w.Write(bytes_Repeat("b", 200))
	}))
	defer srv.Close()
	rec := testRec(store.DialectEleven, srv.URL)
	rec.AuthHeader, rec.AuthPrefix = "xi-api-key", "-"
	p, _ := ForRecord(rec, "EK", nil)
	if _, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi", Voice: "v1"}); err != nil {
		t.Fatal(err)
	}
	if gotKey != "EK" || !strings.HasSuffix(gotPath, "/v1/text-to-speech/v1") {
		t.Fatalf("key=%q path=%q", gotKey, gotPath)
	}
}

func TestElevenModelsAndVoices(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"model_id":"eleven_multilingual_v2","name":"Multilingual"},{"model_id":"scribe_v2"}]`))
	})
	mux.HandleFunc("/v1/voices", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Rachel","category":"premade"},{"voice_id":"v2","name":"Мой","category":"cloned"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	rec := testRec(store.DialectEleven, srv.URL)
	p, _ := ForRecord(rec, "K", nil)
	ml := p.(ModelLister)
	models, err := ml.ListModels(context.Background())
	if err != nil || len(models) != 2 || models[1] != "scribe_v2" {
		t.Fatalf("models=%v err=%v", models, err)
	}
	vl := p.(VoiceLister)
	voices, err := vl.ListVoices(context.Background())
	if err != nil || len(voices) != 2 || voices[0].Name != "Rachel" {
		t.Fatalf("voices=%+v err=%v", voices, err)
	}
	if voices[1].Category != "cloned" {
		t.Fatalf("category=%q, ждали cloned", voices[1].Category)
	}
}

func TestElevenPermissionsVsInvalid(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/voices", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("xi-api-key") == "NOPERMS" {
			w.WriteHeader(401)
			w.Write([]byte(`{"detail":{"code":"unauthorized","message":"The API key you used is missing the permission voices_read","status":"missing_permissions"}}`))
			return
		}
		w.WriteHeader(401)
		w.Write([]byte(`{"detail":{"code":"unauthorized","message":"Invalid API key","status":"invalid_api_key"}}`))
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("xi-api-key") == "NOPERMS" {
			w.WriteHeader(401)
			w.Write([]byte(`{"detail":{"code":"unauthorized","message":"The API key you used is missing the permission models_read","status":"missing_permissions"}}`))
			return
		}
		w.WriteHeader(401)
		w.Write([]byte(`{"detail":{"code":"unauthorized","message":"Invalid API key","status":"invalid_api_key"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	rec := testRec(store.DialectEleven, srv.URL)
	rec.AuthHeader, rec.AuthPrefix = "xi-api-key", "-"
	// Нет прав на списки — но ключ валиден.
	res := Check(context.Background(), rec, "NOPERMS")
	if !res.Ok || !strings.Contains(res.Message, "нужны права") {
		t.Fatalf("permissions: %+v", res)
	}
	// Мусорный ключ — честный отказ.
	res = Check(context.Background(), rec, "BAD")
	if res.Ok {
		t.Fatalf("invalid should fail: %+v", res)
	}
}

func TestElevenTranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %s", err)
		}
		if r.FormValue("model_id") != "scribe_v2" {
			t.Errorf("model_id=%q", r.FormValue("model_id"))
		}
		w.Write([]byte(`{"text":"hi there","words":[{"text":"hi","type":"word","start":0,"end":0.3},{"text":" ","type":"spacing","start":0.3,"end":0.3},{"text":"there","type":"word","start":0.3,"end":0.8}]}`))
	}))
	defer srv.Close()
	rec := testRec(store.DialectEleven, srv.URL)
	rec.Models = []string{"scribe_v2"}
	p, _ := ForRecord(rec, "K", nil)
	tr, err := p.Transcribe(context.Background(), TranscribeRequest{Audio: []byte("RIFF"), Filename: "a.wav"})
	if err != nil || tr.Text != "hi there" || len(tr.Words) != 2 {
		t.Fatalf("tr=%+v err=%v", tr, err)
	}
}

func TestBosonTimestamps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"audio":      base64.StdEncoding.EncodeToString(bytes_Repeat("c", 500)),
			"timestamps": []any{map[string]any{"word": "hi", "start": 0, "end": 0.3}},
		})
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectBoson, srv.URL), "K", nil)
	aud, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi"})
	if err != nil || len(aud) != 500 {
		t.Fatalf("boson: %v", err)
	}
}

func TestPredictionsAsync(t *testing.T) {
	var polls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Write([]byte(`{"id":"p1","status":"processing"}`))
			return
		}
		if atomic.AddInt32(&polls, 1) < 2 {
			w.Write([]byte(`{"status":"processing"}`))
			return
		}
		w.Write([]byte(`{"status":"succeeded","output":"done-text"}`))
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectPredict, srv.URL), "K", nil)
	res, err := p.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err != nil || res.Text != "done-text" {
		t.Fatalf("pred: %+v %v", res, err)
	}
}

func TestAtlasAsync(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/model/generateAudio", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"id":"a1","status":"processing"}}`))
	})
	mux.HandleFunc("/api/v1/model/prediction/a1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"status":"completed","outputs":["TRANSCRIPT"],"stt_result":{"text":"TRANSCRIPT","words":[{"text":"w","start":0,"end":1}]}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectAtlas, srv.URL), "K", nil)
	tr, err := p.Transcribe(context.Background(), TranscribeRequest{Audio: []byte("x"), Filename: "a.mp3"})
	if err != nil || tr.Text != "TRANSCRIPT" || len(tr.Words) != 1 {
		t.Fatalf("atlas: %+v %v", tr, err)
	}
}

// seed-asr: язык уходит кодом с регионом; армянский — отказ до запроса.
func TestAtlasASRLang(t *testing.T) {
	var gotLang any
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/model/generateAudio", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		gotLang = b["language"]
		w.Write([]byte(`{"data":{"id":"a1","status":"processing"}}`))
	})
	mux.HandleFunc("/api/v1/model/prediction/a1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"status":"completed","outputs":["T"],"stt_result":{"text":"T"}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	rec := testRec(store.DialectAtlas, srv.URL)
	rec.Models = []string{"bytedance/seed-asr-2.0"}
	p, _ := ForRecord(rec, "K", nil)
	req := TranscribeRequest{Audio: []byte("x"), Filename: "a.mp3", Language: "ru"}
	if _, err := p.Transcribe(context.Background(), req); err != nil || gotLang != "ru-RU" {
		t.Fatalf("ru: language=%v err=%v", gotLang, err)
	}
	gotLang = nil
	req.Language = "hy"
	_, err := p.Transcribe(context.Background(), req)
	if ce, ok := err.(*CallError); !ok || ce.Code != "unsupported" || gotLang != nil {
		t.Fatalf("hy: language=%v err=%v", gotLang, err)
	}
}

func TestAtlasImage(t *testing.T) {
	var fileURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/model/generateImage", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch b["model"] {
		case "m1":
			// Обычные модели: size строкой "WxH".
			if b["prompt"] != "cat" || b["size"] != "512x512" {
				t.Errorf("body=%v", b)
			}
		case "ideogram/v4/turbo/text-to-image":
			// Ideogram: пресет image_size.
			if b["image_size"] != "portrait_9_16" {
				t.Errorf("body=%v", b)
			}
		default:
			t.Errorf("model=%v", b["model"])
		}
		w.Write([]byte(`{"data":{"id":"i1"}}`))
	})
	mux.HandleFunc("/api/v1/model/prediction/i1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"status":"completed","outputs":["` + fileURL + `"]}}`))
	})
	mux.HandleFunc("/i.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("PNGDATA"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fileURL = srv.URL + "/i.png"
	p, _ := ForRecord(testRec(store.DialectAtlas, srv.URL), "K", nil)
	img, err := p.GenerateImage(context.Background(), ImageRequest{Prompt: "cat", Width: 512, Height: 512})
	if err != nil || string(img) != "PNGDATA" {
		t.Fatalf("atlas img: %v", err)
	}
	_, err = p.GenerateImage(context.Background(), ImageRequest{
		Model: "ideogram/v4/turbo/text-to-image", Prompt: "cat", Width: 1080, Height: 1920,
	})
	if err != nil {
		t.Fatalf("atlas ideogram: %v", err)
	}
}

func TestAnthropicHeaders(t *testing.T) {
	var gotKey, gotVer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotVer = r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()
	rec := testRec(store.DialectAnthropic, srv.URL)
	rec.AuthHeader, rec.AuthPrefix = "x-api-key", "-"
	p, _ := ForRecord(rec, "AK", nil)
	if _, err := p.GenerateText(context.Background(), TextRequest{Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	if gotKey != "AK" || gotVer == "" {
		t.Fatalf("key=%q ver=%q", gotKey, gotVer)
	}
}

func TestHFQueue(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			w.WriteHeader(503)
			w.Write([]byte(`{"error":"loading","estimated_time":0.1}`))
			return
		}
		w.Write([]byte(`[{"generated_text":"prompt hi"}]`))
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectHF, srv.URL), "K", nil)
	res, err := p.GenerateText(context.Background(), TextRequest{Prompt: "prompt "})
	if err != nil || res.Text != "hi" {
		t.Fatalf("hf: %+v %v", res, err)
	}
}

// --- цепочка ---

func chainRecs(urls ...string) []*store.ProviderRecord {
	var out []*store.ProviderRecord
	for i, u := range urls {
		r := testRec(store.DialectOpenAI, u)
		r.ID = string(rune('a' + i))
		r.Name = "R" + string(rune('A'+i))
		out = append(out, r)
	}
	return out
}

func TestChainRetrySame(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"slow"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	defer srv.Close()
	keys := NewMemKeyring()
	keys.Set("a", "K")
	c := NewChain(store.ProvText, chainRecs(srv.URL), keys, slog.Default())
	res, err := c.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err != nil || res.Text != "ok" {
		t.Fatalf("chain: %v", err)
	}
	if n != 3 {
		t.Fatalf("попыток %d", n)
	}
	if len(c.Trail()) != 1 || !c.Trail()[0].OK {
		t.Fatalf("trail: %+v", c.Trail())
	}
}

func TestChainFailoverOn401(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"bad key"}}`))
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{}}`))
	}))
	defer good.Close()
	keys := NewMemKeyring()
	keys.Set("a", "K")
	keys.Set("b", "K")
	c := NewChain(store.ProvText, chainRecs(bad.URL, good.URL), keys, slog.Default())
	res, err := c.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err != nil || res.Text != "ok" {
		t.Fatalf("failover: %v", err)
	}
	if len(c.Trail()) != 2 || c.Trail()[0].OK || !c.Trail()[1].OK {
		t.Fatalf("trail: %+v", c.Trail())
	}
}

func TestChainRest(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`boom`))
	}))
	defer bad.Close()
	keys := NewMemKeyring()
	keys.Set("a", "K")
	c := NewChain(store.ProvText, chainRecs(bad.URL), keys, slog.Default())
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		_, _ = c.GenerateText(ctx, TextRequest{Prompt: "hi"})
	}
	if _, resting := c.Resting("a"); !resting {
		t.Fatal("запись должна отдыхать после 3 отказов")
	}
	// Четвёртый вызов — сразу мимо (без HTTP).
	_, err := c.GenerateText(ctx, TextRequest{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "отдыхает") {
		t.Fatalf("rest: %v", err)
	}
}

func TestKieImageFlow(t *testing.T) {
	var fileURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b["model"] != "m1" {
			t.Errorf("model=%v", b["model"])
		}
		in, _ := b["input"].(map[string]any)
		if in["prompt"] != "cat" || in["image_size"] != "portrait_16_9" {
			t.Errorf("input=%v", in)
		}
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"t1"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"state":"success","resultJson":"{\"resultUrls\":[\"` + fileURL + `\"]}"}}`))
	})
	mux.HandleFunc("/file.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("PNGDATA"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fileURL = srv.URL + "/file.png"
	p, _ := ForRecord(testRec(store.DialectKie, srv.URL), "K", nil)
	img, err := p.GenerateImage(context.Background(), ImageRequest{Prompt: "cat", Width: 1080, Height: 1920})
	if err != nil || string(img) != "PNGDATA" {
		t.Fatalf("kie img: %v", err)
	}
}

func TestKieBodyCodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":402,"msg":"no credits"}`))
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectKie, srv.URL), "K", nil)
	_, err := p.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
	ce, ok := err.(*CallError)
	if !ok || ce.Code != "auth" || !strings.Contains(ce.Message, "кредит") {
		t.Fatalf("402: %v", err)
	}
}

func TestKie422Fallback(t *testing.T) {
	var submits int32
	var fileURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		in, _ := b["input"].(map[string]any)
		atomic.AddInt32(&submits, 1)
		if _, has := in["image_size"]; has {
			w.Write([]byte(`{"code":422,"msg":"unknown field image_size"}`))
			return
		}
		if in["prompt"] != "cat" {
			t.Errorf("minimal input=%v", in)
		}
		w.Write([]byte(`{"code":200,"data":{"taskId":"t1"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"state":"success","resultJson":"{\"resultUrls\":[\"` + fileURL + `\"]}"}}`))
	})
	mux.HandleFunc("/f.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("IMG"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fileURL = srv.URL + "/f.png"
	p, _ := ForRecord(testRec(store.DialectKie, srv.URL), "K", nil)
	img, err := p.GenerateImage(context.Background(), ImageRequest{Prompt: "cat", Width: 512, Height: 512})
	if err != nil || string(img) != "IMG" {
		t.Fatalf("fallback: %v", err)
	}
	if submits != 2 {
		t.Fatalf("submits=%d", submits)
	}
}

func TestKieSpeechAndCredits(t *testing.T) {
	var fileURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		in, _ := b["input"].(map[string]any)
		if in["text"] != "hi" || in["voice"] != "Rachel" {
			t.Errorf("input=%v", in)
		}
		w.Write([]byte(`{"code":200,"data":{"taskId":"t2"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"state":"success","resultJson":"{\"resultUrls\":[\"` + fileURL + `\"]}"}}`))
	})
	mux.HandleFunc("/a.mp3", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes_Repeat("m", 300))
	})
	mux.HandleFunc("/api/v1/chat/credit", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer K" {
			w.Write([]byte(`{"code":401,"msg":"bad"}`))
			return
		}
		w.Write([]byte(`{"code":200,"data":42.0}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fileURL = srv.URL + "/a.mp3"
	rec := testRec(store.DialectKie, srv.URL)
	p, _ := ForRecord(rec, "K", nil)
	aud, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi", Voice: "Rachel"})
	if err != nil || len(aud) != 300 {
		t.Fatalf("kie tts: %v", err)
	}
	res := Check(context.Background(), rec, "K")
	if !res.Ok || !strings.Contains(res.Message, "42") {
		t.Fatalf("check: %+v", res)
	}
}

func TestKieInputJSON(t *testing.T) {
	var gotInput map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/createTask") {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			gotInput, _ = b["input"].(map[string]any)
			w.Write([]byte(`{"code":200,"data":{"taskId":"t3"}}`))
			return
		}
		w.Write([]byte(`{"code":200,"data":{"state":"fail","failMsg":"tts says no"}}`))
	}))
	defer srv.Close()
	rec := testRec(store.DialectKie, srv.URL)
	rec.Extra = map[string]string{"input_json": `{"dialogue_turns":[{"text":"{text}"}],"voice":"{voice}"}`}
	p, _ := ForRecord(rec, "K", nil)
	_, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: `say "hi"`, Voice: "V"})
	if err == nil || !strings.Contains(err.Error(), "tts says no") {
		t.Fatalf("fail msg: %v", err)
	}
	turns, _ := gotInput["dialogue_turns"].([]any)
	first, _ := turns[0].(map[string]any)
	if first["text"] != `say "hi"` || gotInput["voice"] != "V" {
		t.Fatalf("template: %v", gotInput)
	}
}

func TestAllDialectsRegistered(t *testing.T) {
	// п.21.1: каждая константа диалекта обязана резолвиться.
	for _, d := range []string{
		store.DialectOpenAI, store.DialectPredict, store.DialectGemini,
		store.DialectAnthropic, store.DialectInworld, store.DialectEleven,
		store.DialectFish, store.DialectBoson, store.DialectAtlas,
		store.DialectHF, store.DialectCF, store.DialectKie,
	} {
		rec := testRec(d, "http://x")
		if _, err := ForRecord(rec, "K", nil); err != nil {
			t.Fatalf("диалект %s: %s", d, err)
		}
	}
	if len(Dialects()) < 12 {
		t.Fatalf("dialects=%v", Dialects())
	}
}

func TestKeySlotShared(t *testing.T) {
	a := testRec(store.DialectOpenAI, "http://x")
	a.ID, a.KeySlot = "a", "atlas"
	b := testRec(store.DialectOpenAI, "http://x")
	b.ID, b.KeySlot = "b", "atlas"
	keys := NewMemKeyring()
	_ = keys.Set(SlotOf(a), "K")
	if !HasKey(keys, b) {
		t.Fatal("общий ключ не виден второй записи")
	}
	if v, _ := GetKey(keys, b); v != "K" {
		t.Fatal("чтение общего ключа")
	}
}

func TestKeySlotLegacyFallback(t *testing.T) {
	a := testRec(store.DialectOpenAI, "http://x")
	a.ID, a.KeySlot = "a", "atlas"
	keys := NewMemKeyring()
	_ = keys.Set("a", "OLD") // ключ, записанный до слотов
	if v, _ := GetKey(keys, a); v != "OLD" {
		t.Fatal("legacy-фолбэк не сработал")
	}
	_ = keys.Set("atlas", "NEW")
	if v, _ := GetKey(keys, a); v != "NEW" {
		t.Fatal("слот должен побеждать legacy")
	}
}

func TestCheckAtlasWithBalance(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public/v1/balance", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer GOOD" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"Invalid API key"}}`))
			return
		}
		w.Write([]byte(`{"value":"15.500000","currency":"usd"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	rec := testRec(store.DialectAtlas, srv.URL)
	rec.Kind = store.ProvImage

	// 1. Плохой ключ -> честная ошибка 401
	resBad := Check(context.Background(), rec, "BAD")
	if resBad.Ok || !strings.Contains(resBad.Message, "401") && !strings.Contains(resBad.Message, "отклонён") {
		t.Fatalf("bad key should fail: %+v", resBad)
	}

	// 2. Хороший ключ -> баланс и список моделей
	resGood := Check(context.Background(), rec, "GOOD")
	if !resGood.Ok || !strings.Contains(resGood.Message, "15.50") {
		t.Fatalf("good key check: %+v", resGood)
	}
	if len(resGood.Models) == 0 {
		t.Fatalf("models should be populated: %+v", resGood)
	}
	t.Logf("check result: %s, models: %v", resGood.Message, resGood.Models[:3])
}

func TestChainCost(t *testing.T) {
	rec := testRec(store.DialectOpenAI, "http://x")
	if c := CostFor(rec, Usage{InputTokens: 1000, OutputTokens: 500}); c != 2.0 {
		t.Fatalf("cost=%g", c)
	}
	rec.PriceUnit = store.UnitMTokens
	if c := CostFor(rec, Usage{InputTokens: 1_000_000, OutputTokens: 500_000}); c != 2.0 {
		t.Fatalf("1m cost=%g", c)
	}
	rec.PriceUnit = store.UnitChars
	rec.Price = 3
	if c := CostFor(rec, Usage{Chars: 2000}); c != 6.0 {
		t.Fatalf("chars cost=%g", c)
	}
}

func TestChainSpeechExtraOverride(t *testing.T) {
	var got struct {
		Stability string `json:"-"`
		Raw       map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got.Raw)
		w.Write(make([]byte, 200)) // «аудио» длиннее порога 100 байт
	}))
	defer srv.Close()
	rec := testRec(store.DialectEleven, srv.URL)
	rec.Kind = store.ProvSpeech
	rec.Extra = map[string]string{"stability": "0.3"}
	keys := NewMemKeyring()
	keys.Set("r1", "K")
	c := NewChain(store.ProvSpeech, []*store.ProviderRecord{rec}, keys, slog.Default())
	_, err := c.SynthesizeSpeech(context.Background(), SpeechRequest{
		Voice: "v1", Text: "hi", Extra: map[string]string{"stability": "0.9"},
	})
	if err != nil {
		t.Fatalf("speech: %v", err)
	}
	vs, _ := got.Raw["voice_settings"].(map[string]any)
	if vs["stability"] != "0.9" {
		t.Fatalf("stability=%v, ждали разовый 0.9", vs["stability"])
	}
	if rec.Extra["stability"] != "0.3" {
		t.Fatal("запись мутирована — overrides должны идти в клон")
	}
}

func TestElevenVoicesPagination(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/voices", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("next_page_token") == "" {
			w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"A","category":"premade"}],"has_more":true,"next_page_token":"p2"}`))
			return
		}
		w.Write([]byte(`{"voices":[{"voice_id":"v2","name":"Riko","category":"cloned"}],"has_more":false}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectEleven, srv.URL), "K", nil)
	voices, err := p.(VoiceLister).ListVoices(context.Background())
	if err != nil || len(voices) != 2 || voices[1].Name != "Riko" {
		t.Fatalf("voices=%+v err=%v", voices, err)
	}
}

func TestGeminiVoicesAPI(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1beta/voices", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page_token") == "" {
			w.Write([]byte(`{"voices":[{"id":"Kore","display_name":"Kore","type":"prebuilt"}],"next_page_token":"p2"}`))
			return
		}
		w.Write([]byte(`{"voices":[{"id":"voice_abc","display_name":"Riko","type":"replicated"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectGemini, srv.URL), "K", nil)
	voices, err := p.(VoiceLister).ListVoices(context.Background())
	if err != nil || len(voices) != 2 {
		t.Fatalf("voices=%+v err=%v", voices, err)
	}
	if voices[1].ID != "voice_abc" || voices[1].Name != "Riko" || voices[1].Category != "replicated" {
		t.Fatalf("мэппинг: %+v", voices[1])
	}
}

func TestGeminiVoicesFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
	}))
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectGemini, srv.URL), "K", nil)
	voices, err := p.(VoiceLister).ListVoices(context.Background())
	if err != nil || len(voices) != 30 {
		t.Fatalf("fallback: n=%d err=%v", len(voices), err)
	}
	if voices[0].ID != "Zephyr" || voices[0].Category != "prebuilt" {
		t.Fatalf("fallback[0]: %+v", voices[0])
	}
	_, offline, apiErr := p.(VoiceListerEx).ListVoicesEx(context.Background())
	if !offline || apiErr == nil {
		t.Fatalf("ex: offline=%v apiErr=%v", offline, apiErr)
	}
}

func TestKieGeminiDialogueInput(t *testing.T) {
	var fileURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		in, _ := b["input"].(map[string]any)
		sp, _ := in["speakers"].([]any)
		dt, _ := in["dialogue_turns"].([]any)
		if len(sp) != 1 || len(dt) != 1 {
			t.Errorf("input=%v", in)
		} else {
			s0, _ := sp[0].(map[string]any)
			d0, _ := dt[0].(map[string]any)
			if s0["voice_name"] != "Riko" || d0["text"] != "hi" || d0["speaker_id"] != "Speaker 1" {
				t.Errorf("input=%v", in)
			}
		}
		w.Write([]byte(`{"code":200,"data":{"taskId":"t3"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"state":"success","resultJson":"{\"resultUrls\":[\"` + fileURL + `\"]}"}}`))
	})
	mux.HandleFunc("/a.mp3", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes_Repeat("m", 300))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fileURL = srv.URL + "/a.mp3"
	rec := testRec(store.DialectKie, srv.URL)
	rec.Models = []string{"google/gemini-3-8-flash-tts"}
	p, _ := ForRecord(rec, "K", nil)
	aud, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi", Voice: "Riko"})
	if err != nil || len(aud) != 300 {
		t.Fatalf("kie gemini tts: %v", err)
	}
	// Без голоса — внятная ошибка до запроса.
	if _, err := p.SynthesizeSpeech(context.Background(), SpeechRequest{Text: "hi"}); err == nil {
		t.Fatal("ждали ошибку 'нужен голос'")
	}
}

func TestChainSkipsKeyless(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{}}`))
	}))
	defer srv.Close()
	// Смешанная цепочка: запись без ключа молча пропускается.
	keys := NewMemKeyring()
	keys.Set("b", "K")
	c := NewChain(store.ProvText, chainRecs(srv.URL, srv.URL), keys, slog.Default())
	res, err := c.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err != nil || res.Text != "ok" {
		t.Fatalf("chain: %v", err)
	}
	for _, a := range c.Trail() {
		if strings.Contains(a.Error, "ключа") {
			t.Fatalf("шум в следе: %+v", a)
		}
	}
	if len(c.Trail()) != 1 || !c.Trail()[0].OK {
		t.Fatalf("trail: %+v", c.Trail())
	}
	// Все без ключей — внятная ошибка со списком.
	c2 := NewChain(store.ProvText, chainRecs(srv.URL, srv.URL), NewMemKeyring(), slog.Default())
	_, err = c2.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "нет записей с ключами") {
		t.Fatalf("err=%v", err)
	}
	// Одна запись без ключа — точное указание.
	c3 := NewChain(store.ProvText, chainRecs(srv.URL)[:1], NewMemKeyring(), slog.Default())
	_, err = c3.GenerateText(context.Background(), TextRequest{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "не вписан ключ") {
		t.Fatalf("err=%v", err)
	}
}

func TestKieImageSizeFamilies(t *testing.T) {
	if got := kieAspect(1080, 1920); got != "9:16" {
		t.Fatalf("9:16 -> %s", got)
	}
	if got := kieAspect(1920, 1080); got != "16:9" {
		t.Fatalf("16:9 -> %s", got)
	}
	if got := kieAspect(1024, 1024); got != "1:1" {
		t.Fatalf("1:1 -> %s", got)
	}
	var mu sync.Mutex
	got := map[string]map[string]any{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		got[b["model"].(string)], _ = b["input"].(map[string]any)
		mu.Unlock()
		w.Write([]byte(`{"code":200,"data":{"taskId":"t9"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"state":"success","resultJson":"{\"resultUrls\":[]}"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	p, _ := ForRecord(testRec(store.DialectKie, srv.URL), "K", nil)
	_, _ = p.GenerateImage(context.Background(), ImageRequest{Model: "seedream/4.5-text-to-image", Prompt: "x", Width: 1080, Height: 1920})
	_, _ = p.GenerateImage(context.Background(), ImageRequest{Model: "ideogram/v3-text-to-image", Prompt: "x", Width: 1080, Height: 1920})
	mu.Lock()
	defer mu.Unlock()
	if got["seedream/4.5-text-to-image"]["aspect_ratio"] != "9:16" {
		t.Fatalf("4.5: %v", got["seedream/4.5-text-to-image"])
	}
	if _, ok := got["seedream/4.5-text-to-image"]["image_size"]; ok {
		t.Fatalf("4.5 лишний image_size: %v", got["seedream/4.5-text-to-image"])
	}
	if got["ideogram/v3-text-to-image"]["image_size"] != "portrait_16_9" {
		t.Fatalf("ideogram: %v", got["ideogram/v3-text-to-image"])
	}
}
