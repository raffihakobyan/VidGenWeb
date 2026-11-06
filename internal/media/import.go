package media

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"vidgen-web/internal/store"
)

// Importer — импорт файлов в библиотеку (§5).
type Importer struct {
	FFProbePath string
	FFmpegPath  string
	DerivedDir  string // корень производных (миниатюры/волны/прокси)
}

// NewID генерирует id ассета/задачи (16 случайных байт hex).
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Import зондирует файл, считает хеш и строит запись библиотеки.
// Файл не копируется: библиотека ссылается на путь + хеш (relink при переезде).
// progress — 0..1 (хеш 0..0.5, проба 0.5..1). Возвращает запись и сведения пробы.
func (im *Importer) Import(path string, progress func(float64)) (*store.Asset, *Info, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, fmt.Errorf("путь: %w", err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, nil, fmt.Errorf("файл недоступен: %w", err)
	}
	if st.IsDir() {
		return nil, nil, fmt.Errorf("это папка, а не медиафайл")
	}
	report := func(f float64) {
		if progress != nil {
			progress(f)
		}
	}
	sum, err := HashFile(abs, func(f float64) { report(f * 0.5) })
	if err != nil {
		return nil, nil, fmt.Errorf("посчитать хеш: %w", err)
	}
	report(0.55)
	info, err := Probe(im.FFProbePath, abs)
	if err != nil {
		return nil, nil, err
	}
	report(1)
	return &store.Asset{
		ID:           NewID(),
		Path:         abs,
		SHA256:       sum,
		Kind:         info.Kind,
		Name:         filepath.Base(abs),
		SizeBytes:    st.Size(),
		Width:        info.Width,
		Height:       info.Height,
		FPSNum:       info.FPSNum,
		FPSDen:       info.FPSDen,
		DurTicks:     info.Duration.Ticks,
		DurTimescale: int32(info.Duration.Timescale),
		SampleRate:   info.SampleRate,
		Channels:     info.Channels,
		HasVideo:     info.HasVideo,
		HasAudio:     info.HasAudio,
	}, info, nil
}

// VerifyHash сверяет хеш файла (тихий relink при совпадении, §5).
func VerifyHash(path, want string) bool {
	sum, err := HashFile(path, nil)
	return err == nil && sum == want
}
