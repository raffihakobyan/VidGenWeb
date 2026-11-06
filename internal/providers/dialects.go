package providers

import (
	"sort"

	"vidgen-web/internal/store"
)

// DialectCtor строит провайдера записи.
type DialectCtor func(rec *store.ProviderRecord, key string, progress ProgressFunc) Provider

var dialectReg = map[string]DialectCtor{}

// RegisterDialect регистрирует диалект (из init файла диалекта, без правок ядра — п.21.1).
func RegisterDialect(id string, ctor DialectCtor) {
	dialectReg[id] = ctor
}

// Dialects возвращает зарегистрированные id.
func Dialects() []string {
	var out []string
	for id := range dialectReg {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
