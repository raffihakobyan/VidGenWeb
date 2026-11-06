package providers

import (
	"fmt"

	"github.com/zalando/go-keyring"
	"vidgen-web/internal/store"
)

// Keystore — хранилище ключей (keyring ОС; в тестах — память).
type Keystore interface {
	Get(recordID string) (string, error)
	Set(recordID, key string) error
	Delete(recordID string) error
	Has(recordID string) bool
}

// KeyringService — имя сервиса в keyring ОС.
const KeyringService = "vidgen-web"

// SlotOf возвращает слот ключа записи: общий key_slot или свой id.
func SlotOf(rec *store.ProviderRecord) string {
	if rec.KeySlot != "" {
		return rec.KeySlot
	}
	return rec.ID
}

// GetKey читает ключ записи: слот, затем legacy id (ключи, записанные
// до введения слотов, продолжают работать).
func GetKey(ks Keystore, rec *store.ProviderRecord) (string, error) {
	if v, err := ks.Get(SlotOf(rec)); err == nil {
		return v, nil
	}
	if SlotOf(rec) != rec.ID {
		return ks.Get(rec.ID)
	}
	return "", ErrNoKey
}

// HasKey проверяет наличие ключа (слот или legacy).
func HasKey(ks Keystore, rec *store.ProviderRecord) bool {
	_, err := GetKey(ks, rec)
	return err == nil
}

// OSKeyring — системный keyring (Credential Manager / Keychain / Secret Service).
type OSKeyring struct{}

// ErrNoKey — ключа нет.
var ErrNoKey = fmt.Errorf("ключа нет в keyring")

func keyUser(recordID string) string { return "provider:" + recordID }

// Get читает ключ.
func (OSKeyring) Get(recordID string) (string, error) {
	v, err := keyring.Get(KeyringService, keyUser(recordID))
	if err == keyring.ErrNotFound {
		return "", ErrNoKey
	}
	if err != nil {
		return "", fmt.Errorf("keyring: %w", err)
	}
	return v, nil
}

// Set пишет ключ.
func (OSKeyring) Set(recordID, key string) error {
	if err := keyring.Set(KeyringService, keyUser(recordID), key); err != nil {
		return fmt.Errorf("записать ключ в keyring: %w", err)
	}
	return nil
}

// Delete удаляет ключ.
func (OSKeyring) Delete(recordID string) error {
	if err := keyring.Delete(KeyringService, keyUser(recordID)); err != nil {
		if err == keyring.ErrNotFound {
			return nil
		}
		return fmt.Errorf("удалить ключ: %w", err)
	}
	return nil
}

// Has проверяет наличие ключа.
func (k OSKeyring) Has(recordID string) bool {
	_, err := k.Get(recordID)
	return err == nil
}

// MemKeyring — ключи в памяти (тесты).
type MemKeyring struct {
	Keys map[string]string
}

// NewMemKeyring создаёт пустое хранилище.
func NewMemKeyring() *MemKeyring { return &MemKeyring{Keys: map[string]string{}} }

// Get читает ключ.
func (m *MemKeyring) Get(recordID string) (string, error) {
	v, ok := m.Keys[recordID]
	if !ok {
		return "", ErrNoKey
	}
	return v, nil
}

// Set пишет ключ.
func (m *MemKeyring) Set(recordID, key string) error {
	m.Keys[recordID] = key
	return nil
}

// Delete удаляет ключ.
func (m *MemKeyring) Delete(recordID string) error {
	delete(m.Keys, recordID)
	return nil
}

// Has проверяет наличие.
func (m *MemKeyring) Has(recordID string) bool {
	_, ok := m.Keys[recordID]
	return ok
}
