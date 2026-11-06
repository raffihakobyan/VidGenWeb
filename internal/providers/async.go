package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ProgressFunc сообщает прогресс долгого ожидания (0..1, подпись).
type ProgressFunc func(p float64, msg string)

// pollStatus — опрос статуса: poll возвращает (done, failed, failedMsg).
// Ждёт до AsyncWaitMax, опрашивая каждые 2–5 с, с прогрессом.
func pollStatus(ctx context.Context, progress ProgressFunc, poll func() (done bool, failed bool, failMsg string, err error)) error {
	start := time.Now()
	interval := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return netErr(ctx, ctx.Err())
		}
		done, failed, failMsg, err := poll()
		if err != nil {
			return err
		}
		if failed {
			if failMsg == "" {
				failMsg = "задача провалена провайдером"
			}
			return fmt.Errorf("%s", failMsg)
		}
		if done {
			return nil
		}
		elapsed := time.Since(start)
		if elapsed > AsyncWaitMax {
			return &CallError{Code: "timeout",
				Message: "провайдер не уложился в 5 минут ожидания."}
		}
		if progress != nil {
			progress(elapsed.Seconds()/AsyncWaitMax.Seconds(),
				fmt.Sprintf("ожидание… %dс", int(elapsed.Seconds())))
		}
		select {
		case <-ctx.Done():
			return netErr(ctx, ctx.Err())
		case <-time.After(interval):
		}
		if interval < 5*time.Second {
			interval += time.Second
		}
	}
}

// outputString извлекает текст из predictions-output (string|[]|{text}).
func outputString(out any) (string, bool) {
	switch v := out.(type) {
	case string:
		return v, v != ""
	case []any:
		var parts []string
		for _, e := range v {
			if s, ok := e.(string); ok && s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) == 0 {
			return "", false
		}
		if len(parts) == 1 {
			return parts[0], true
		}
		joined, _ := json.Marshal(parts)
		_ = joined
		out2 := ""
		for i, p := range parts {
			if i > 0 {
				out2 += "\n"
			}
			out2 += p
		}
		return out2, true
	case map[string]any:
		for _, k := range []string{"text", "response", "output", "generated_text"} {
			if s, ok := v[k].(string); ok && s != "" {
				return s, true
			}
		}
	}
	return "", false
}

// outputURL извлекает URL/байты медиа из predictions-output.
func outputURL(out any) (url string, b64 string, ok bool) {
	switch v := out.(type) {
	case string:
		if isURL(v) {
			return v, "", true
		}
		return "", "", false
	case []any:
		if len(v) > 0 {
			return outputURL(v[0])
		}
	case map[string]any:
		for _, k := range []string{"url", "image", "images", "audio", "video", "file"} {
			if e, has := v[k]; has {
				if u, b, ok := outputURL(e); ok {
					return u, b, ok
				}
			}
		}
		if d, ok := v["data"].(string); ok && len(d) > 100 {
			return "", d, true
		}
	}
	return "", "", false
}

func isURL(s string) bool {
	return len(s) > 10 && (s[:7] == "http://" || s[:8] == "https://")
}
