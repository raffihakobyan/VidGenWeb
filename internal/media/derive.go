package media

import (
	"context"

	"vidgen-web/internal/store"
)

// Derive строит производные ассета: миниатюру, волну, прокси при нужде.
// Используется генеративными задачами и конвейером (импорт делает то же).
func Derive(ctx context.Context, im *Importer, st *store.Store, assetID, tmpDir string, logf func(string, ...any)) {
	a, err := st.GetAsset(assetID)
	if err != nil {
		return
	}
	durSec := float64(a.DurTicks) / float64(a.DurTimescale)
	thumb, err := im.MakeThumbnail(ctx, tmpDir, a.Path, a.ID, durSec, a.Kind)
	if err != nil && logf != nil {
		logf("миниатюра: %s", err)
	}
	wave, err := im.MakeWaveform(ctx, a.Path, a.ID, durSec, a.HasAudio)
	if err != nil && logf != nil {
		logf("волна: %s", err)
	}
	proxy := ""
	if info, err := Probe(im.FFProbePath, a.Path); err == nil && NeedsProxy(info) {
		if p, err := im.MakeProxy(ctx, tmpDir, a.Path, a.ID, durSec, nil); err != nil {
			if logf != nil {
				logf("прокси: %s", err)
			}
		} else {
			proxy = p
		}
	}
	_ = st.SetAssetDerived(a.ID, proxy, thumb, wave)
}
