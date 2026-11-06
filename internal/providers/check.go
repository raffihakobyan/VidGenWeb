package providers

import (
	"context"
	"fmt"
	"strings"

	"vidgen-web/internal/store"
)

// CheckResult — итог проверки записи.
type CheckResult struct {
	Ok      bool     `json:"ok"`
	Message string   `json:"message"`
	Models  []string `json:"models,omitempty"`
	Voices  []Voice  `json:"voices,omitempty"`
}

// Check проверяет запись: ключ — самым дешёвым списочным вызовом диалекта.
// Ok=true — запись готова к работе; Message честно говорит глубину проверки.
func Check(ctx context.Context, rec *store.ProviderRecord, key string) CheckResult {
	if key == "" {
		return CheckResult{Ok: false, Message: "нет ключа — впишите ключ записи"}
	}
	p, err := ForRecord(rec, key, nil)
	if err != nil {
		return CheckResult{Ok: false, Message: err.Error()}
	}
	// Баланс (Atlas Cloud).
	if bal, ok := p.(Balancer); ok {
		bStr, err := bal.Balance(ctx)
		if err != nil {
			return CheckResult{Ok: false, Message: checkErr(err)}
		}
		models := rec.Models
		if ml, ok := p.(ModelLister); ok {
			if mList, err := ml.ListModels(ctx); err == nil && len(mList) > 0 {
				models = mList
			}
		}
		return CheckResult{
			Ok:      true,
			Message: fmt.Sprintf("ключ принят, баланс: %s, моделей: %d", bStr, len(models)),
			Models:  models,
		}
	}
	// Баланс (kie) — заодно проверяет ключ.
	if cr, ok := p.(Crediter); ok {
		credits, err := cr.Credits(ctx)
		if err != nil {
			return CheckResult{Ok: false, Message: checkErr(err)}
		}
		models := rec.Models
		if ml, ok := p.(ModelLister); ok {
			if mList, err := ml.ListModels(ctx); err == nil && len(mList) > 0 {
				models = mList
			}
		}
		return CheckResult{
			Ok:      true,
			Message: fmt.Sprintf("ключ принят, кредитов: %d, моделей: %d", credits, len(models)),
			Models:  models,
		}
	}
	// Голоса (eleven, gemini) + заодно модели.
	if vl, ok := p.(VoiceLister); ok {
		var voices []Voice
		var verr error
		if ex, ok := p.(VoiceListerEx); ok {
			var offline bool
			var apiErr error
			voices, offline, apiErr = ex.ListVoicesEx(ctx)
			if offline && apiErr != nil {
				verr = apiErr // запасной список — ключ не проверен
			}
		} else {
			voices, verr = vl.ListVoices(ctx)
		}
		models, merr := rec.Models, error(nil)
		if ml, ok := p.(ModelLister); ok {
			if mList, err := ml.ListModels(ctx); err == nil {
				models = mList
			} else {
				merr = err
			}
		}
		if verr == nil {
			msg := fmt.Sprintf("ключ принят, голосов: %d, моделей: %d", len(voices), len(models))
			if merr != nil && !isPermissionsErr(merr) {
				msg += " (модели: " + checkErr(merr) + ")"
			}
			return CheckResult{Ok: true, Message: msg, Models: models, Voices: voices}
		}
		// Списки без прав — ключ при этом валиден: вписать вручную.
		if isPermissionsErr(verr) && (merr == nil || isPermissionsErr(merr)) {
			var missing []string
			if isPermissionsErr(verr) {
				missing = append(missing, "voices_read")
			}
			if isPermissionsErr(merr) {
				missing = append(missing, "models_read")
			}
			return CheckResult{Ok: true,
				Message: fmt.Sprintf("ключ рабочий, но нужны права: %s (на elevenlabs.io → API Keys → включите их, либо впишите модели/голоса вручную)",
					strings.Join(missing, ", ")),
				Models: rec.Models}
		}
		if verr != nil {
			return CheckResult{Ok: false, Message: checkErr(verr)}
		}
		return CheckResult{Ok: false, Message: checkErr(merr)}
	}
	// Модели.
	if ml, ok := p.(ModelLister); ok {
		models, err := ml.ListModels(ctx)
		if err != nil {
			// Ручной ввод — не провал: ключ сохранён, модели из записи.
			if isManualErr(err) {
				return CheckResult{Ok: true,
					Message: "ключ сохранён (список недоступен — модели вводятся вручную)",
					Models:  rec.Models}
			}
			return CheckResult{Ok: false, Message: checkErr(err)}
		}
		if len(models) == 0 {
			return CheckResult{Ok: true,
				Message: "ключ принят, список пуст — впишите модели вручную",
				Models:  rec.Models}
		}
		return CheckResult{Ok: true,
			Message: fmt.Sprintf("ключ принят, моделей: %d", len(models)),
			Models:  models}
	}
	return CheckResult{Ok: true, Message: "ключ сохранён", Models: rec.Models}
}

// isPermissionsErr — ошибка нехватки прав (ключ валиден).
func isPermissionsErr(err error) bool {
	ce, ok := err.(*CallError)
	return ok && ce.Code == "permissions"
}

func checkErr(err error) string {
	if ce, ok := err.(*CallError); ok {
		switch ce.Code {
		case "auth":
			return "ключ отклонён провайдером — проверьте ключ"
		case "network":
			return "нет соединения: " + ce.Message
		case "timeout":
			return "провайдер не ответил вовремя"
		}
		return ce.Message
	}
	return err.Error()
}

// isManualErr — ошибка «впишите вручную».
func isManualErr(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return containsFold(s, "вручную") || containsFold(s, "manual")
}

func containsFold(s, sub string) bool {
	return len(s) >= len(sub) && hasFold(s, sub)
}

func hasFold(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if foldEqual(s[i:i+len(sub)], sub) {
			return true
		}
	}
	return false
}

func foldEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 32
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 32
		}
		if ca != cb {
			return false
		}
	}
	return true
}
