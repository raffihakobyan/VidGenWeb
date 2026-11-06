// Package media — импорт, зондирование, прокси, волны, миниатюры (§5).
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"vidgen-web/internal/timeline"
)

// ProbeTimeout — потолок зондирования одного файла.
const ProbeTimeout = 60 * time.Second

// Info — результат зондирования ffprobe.
type Info struct {
	Kind       string // video|audio|image
	Width      int
	Height     int
	FPSNum     int
	FPSDen     int
	Duration   timeline.Time
	SampleRate int
	Channels   int
	HasVideo   bool
	HasAudio   bool
	VideoCodec string
	AudioCodec string
	BitRate    int64 // бит/с из формата (0 — неизвестно)
}

var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".bmp": true, ".tiff": true, ".tif": true, ".heic": true, ".heif": true,
}

type ffProbeOut struct {
	Streams []ffStream `json:"streams"`
	Format  ffFormat   `json:"format"`
}

type ffStream struct {
	CodecType  string `json:"codec_type"`
	CodecName  string `json:"codec_name"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	RFrameRate string `json:"r_frame_rate"`
	SampleRate string `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Duration   string `json:"duration"`
	// Disposition.AttachedPic — вшитая обложка (mp3, m4a): картинка в
	// контейнере звука, а не видеодорожка.
	Disposition struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
}

type ffFormat struct {
	Duration string `json:"duration"`
	BitRate  string `json:"bit_rate"`
}

// Probe зондирует файл через ffprobe. Пустой ffprobePath = искать в PATH.
func Probe(ffprobePath, path string) (*Info, error) {
	if ffprobePath == "" {
		ffprobePath = "ffprobe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), ProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffprobePath,
		"-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("ffprobe не уложился в %s", ProbeTimeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("ffprobe: %s", firstLine(msg))
	}
	var out ffProbeOut
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("разобрать ответ ffprobe: %w", err)
	}
	return toInfo(path, &out)
}

func toInfo(path string, out *ffProbeOut) (*Info, error) {
	info := &Info{FPSDen: 1}
	for _, st := range out.Streams {
		switch st.CodecType {
		case "video":
			if st.Disposition.AttachedPic != 0 {
				continue // обложка: иначе mp3 с картинкой становился «видео»
			}
			info.HasVideo = true
			if info.VideoCodec == "" {
				info.VideoCodec = st.CodecName
				info.Width, info.Height = st.Width, st.Height
				info.FPSNum, info.FPSDen = parseRate(st.RFrameRate)
			}
		case "audio":
			info.HasAudio = true
			if info.AudioCodec == "" {
				info.AudioCodec = st.CodecName
				info.SampleRate, _ = strconv.Atoi(st.SampleRate)
				info.Channels = st.Channels
			}
		}
	}
	if !info.HasVideo && !info.HasAudio {
		return nil, fmt.Errorf("в файле нет ни видео, ни аудио")
	}
	if br, err := strconv.ParseInt(out.Format.BitRate, 10, 64); err == nil && br > 0 {
		info.BitRate = br
	}
	// Длительность: сначала потоки, потом формат.
	dur := ""
	for _, st := range out.Streams {
		if st.Duration != "" && st.Duration != "N/A" {
			dur = st.Duration
			break
		}
	}
	if dur == "" {
		dur = out.Format.Duration
	}
	info.Duration = parseDuration(dur)
	// Вид: картинка — по расширению (ffprobe видит её как mjpeg/png-поток).
	if imageExts[strings.ToLower(filepath.Ext(path))] && !info.HasAudio {
		info.Kind = "image"
		info.HasVideo = false
	} else if info.HasVideo {
		info.Kind = "video"
	} else {
		info.Kind = "audio"
	}
	return info, nil
}

// parseRate разбирает "30000/1001" → (30000, 1001).
func parseRate(s string) (int, int) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 {
		return 0, 1
	}
	num, err1 := strconv.Atoi(parts[0])
	den, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || den == 0 {
		return 0, 1
	}
	return num, den
}

// parseDuration переводит секунды строкой в тики базового масштаба.
// float — только для разбора внешнего ответа, хранится рационально.
func parseDuration(s string) timeline.Time {
	sec, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || sec < 0 {
		return timeline.At(0, timeline.BaseTimescale)
	}
	return timeline.At(int64(sec*float64(timeline.BaseTimescale)+0.5), timeline.BaseTimescale)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
