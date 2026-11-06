package providers

import (
	"context"
	"fmt"

	"vidgen-web/internal/store"
)

// ForRecord строит провайдера под запись. progress — для async-ожиданий.
func ForRecord(rec *store.ProviderRecord, key string, progress ProgressFunc) (Provider, error) {
	if ctor, ok := dialectReg[rec.Dialect]; ok {
		return ctor(rec, key, progress), nil
	}
	return nil, fmt.Errorf("неизвестный диалект: %s", rec.Dialect)
}

// ModelLister — диалекты со списком моделей.
type ModelLister interface {
	ListModels(ctx context.Context) ([]string, error)
}

// VoiceLister — диалекты со списком голосов.
type VoiceLister interface {
	ListVoices(ctx context.Context) ([]Voice, error)
}

// VoiceListerEx — список с признаком офлайна: offline=true значит,
// что API недоступен и отданы статичные подсказки (не весь список).
// apiErr — исходная ошибка API (для честной проверки записи).
type VoiceListerEx interface {
	ListVoicesEx(ctx context.Context) (voices []Voice, offline bool, apiErr error)
}

// VoiceFile — образец голоса для клонирования.
type VoiceFile struct {
	Filename string
	Data     []byte
}

// CreateVoiceRequest — клонирование голоса из образцов.
type CreateVoiceRequest struct {
	Name        string
	Description string
	Files       []VoiceFile
}

// VoiceCloner — диалекты с клонированием голоса (свой голос из образца).
type VoiceCloner interface {
	CreateVoice(ctx context.Context, req CreateVoiceRequest) (Voice, error)
}

// Crediter — диалекты с целочисленным балансом/кредитами (kie.ai).
type Crediter interface {
	Credits(ctx context.Context) (int, error)
}

// Balancer — диалекты с денежным балансом (Atlas Cloud).
type Balancer interface {
	Balance(ctx context.Context) (string, error)
}
