package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"vidgen-web/internal/media"
	"vidgen-web/internal/store"
)

// Виды задач медиа (§12).
const (
	KindMediaImport = "media.import"
	KindMediaProxy  = "media.proxy"
)

// NewImportHandler строит обработчик media.import {path}:
// проба + запись + миниатюра + волна; прокси — отдельной задачей следом.
// allowed — проверка разрешённых корней (§17), notify будит очередь.
func NewImportHandler(st *store.Store, im *media.Importer, allowed func(string) bool, notify func()) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.Path == "" {
			return "", 0, errors.New("в задаче нет пути к файлу")
		}
		if !allowed(p.Path) {
			return "", 0, errors.New("путь вне разрешённых корней — импорт отклонён")
		}
		jc.Logf("импорт: %s", shorten(p.Path))
		asset, info, err := im.Import(p.Path, func(f float64) {
			jc.Progress(f*0.5, "зондирование…")
		})
		if err != nil {
			return "", 0, err
		}
		if jc.Cancelled() {
			return "", 0, errors.New("отменена")
		}
		id, existed, err := st.UpsertAsset(asset)
		if err != nil {
			return "", 0, fmt.Errorf("записать в библиотеку: %w", err)
		}
		if existed {
			jc.Logf("дедупликация: файл уже в библиотеке")
		}
		durSec := float64(asset.DurTicks) / 60000
		jc.Progress(0.55, "миниатюра…")
		thumb, err := im.MakeThumbnail(ctx, jc.TmpDir, asset.Path, id, durSec, asset.Kind)
		if err != nil {
			jc.Logf("миниатюра не удалась: %s (продолжаем без неё)", err)
		}
		if jc.Cancelled() {
			return "", 0, errors.New("отменена")
		}
		jc.Progress(0.7, "волна громкости…")
		wave, err := im.MakeWaveform(ctx, asset.Path, id, durSec, asset.HasAudio)
		if err != nil {
			jc.Logf("волна не удалась: %s (продолжаем без неё)", err)
		}
		if thumb+wave != "" {
			_ = st.SetAssetDerived(id, "", thumb, wave)
		}
		if media.NeedsProxy(info) {
			jc.Logf("тяжёлый файл — ставлю прокси следом")
			params, _ := json.Marshal(map[string]any{"assetId": id})
			if _, err := st.CreateJobFull(media.NewID(), KindMediaProxy, string(params), 0, ""); err != nil {
				jc.Logf("не поставить прокси: %s", err)
			} else if notify != nil {
				notify()
			}
		}
		jc.Progress(1, "готово")
		res, _ := json.Marshal(map[string]any{"assetId": id, "dedup": existed})
		return string(res), 0, nil
	}
}

// NewProxyHandler строит обработчик media.proxy {assetId}.
func NewProxyHandler(st *store.Store, im *media.Importer) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			AssetID string `json:"assetId"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.AssetID == "" {
			return "", 0, errors.New("в задаче нет assetId")
		}
		a, err := st.GetAsset(p.AssetID)
		if err != nil {
			return "", 0, errors.New("ассет не найден в библиотеке")
		}
		if a.Kind != "video" {
			return "", 0, errors.New("прокси нужен только для видео")
		}
		jc.Logf("прокси 720p: %s", a.Name)
		durSec := float64(a.DurTicks) / 60000
		proxy, err := im.MakeProxy(ctx, jc.TmpDir, a.Path, a.ID, durSec, func(f float64) {
			jc.Progress(f, "сборка прокси…")
		})
		if err != nil {
			if ctx.Err() != nil || jc.Cancelled() {
				return "", 0, errors.New("отменена")
			}
			return "", 0, err
		}
		_ = st.SetAssetDerived(a.ID, proxy, a.ThumbPath, a.WavePath)
		jc.Progress(1, "готово")
		res, _ := json.Marshal(map[string]any{"assetId": a.ID, "proxy": proxy})
		return string(res), 0, nil
	}
}

// shorten прячет пользовательские пути из логов (§18: без полных путей).
func shorten(path string) string {
	if len(path) > 60 {
		return "…" + path[len(path)-59:]
	}
	return path
}
