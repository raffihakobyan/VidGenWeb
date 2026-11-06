// Package config — пути, порт, токен. Сервер слушает только loopback (§17).
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Defaults.
const (
	DefaultPort   = 12797
	TokenBytes    = 32
	TokenFilePerm = 0o600
	DataDirPerm   = 0o755
	LogMaxBytes   = 10 << 20 // 10 МБ на файл, дальше ротация (§18)
)

// Version подставляется релизным скриптом (ldflags), иначе dev.
var Version = "1.0.0-dev"

// Config — все настройки сервера из флагов/окружения.
type Config struct {
	DataDir    string   // корень данных приложения
	Port       int      // порт на 127.0.0.1
	Roots      []string // разрешённые корни проектов (§17)
	LogLevel   string   // debug|info|warn|error
	FFmpegPath string   // путь к ffmpeg ("" = искать в PATH)
}

// Derived paths.
func (c *Config) DBPath() string      { return filepath.Join(c.DataDir, "vidgen.db") }
func (c *Config) TokenPath() string   { return filepath.Join(c.DataDir, "token") }
func (c *Config) LogPath() string     { return filepath.Join(c.DataDir, "logs", "vidgen.log") }
func (c *Config) JobsDir() string     { return filepath.Join(c.DataDir, "jobs") }
func (c *Config) DerivedDir() string  { return filepath.Join(c.DataDir, "derived") }
func (c *Config) PreviewDir() string  { return filepath.Join(c.DataDir, "preview") }
func (c *Config) ProjectsDir() string { return filepath.Join(c.DataDir, "projects") }
func (c *Config) ExportsDir() string  { return filepath.Join(c.DataDir, "exports") }

// Default возвращает конфиг с каталогом данных ОС.
func Default() *Config {
	home, _ := os.UserHomeDir()
	data := filepath.Join(home, ".vidgen-web")
	return &Config{DataDir: data, Port: DefaultPort, LogLevel: "info"}
}

// EnsureDirs создаёт каталог данных, логи и временные папки задач.
func (c *Config) EnsureDirs() error {
	for _, d := range []string{c.DataDir, filepath.Dir(c.LogPath()), c.JobsDir(), c.DerivedDir(), c.PreviewDir(), c.ProjectsDir(), c.ExportsDir()} {
		if err := os.MkdirAll(d, DataDirPerm); err != nil {
			return fmt.Errorf("создать каталог %s: %w", d, err)
		}
	}
	return nil
}

// LoadOrCreateToken читает токен доступа к API или создаёт новый (0600).
func (c *Config) LoadOrCreateToken() (string, error) {
	if b, err := os.ReadFile(c.TokenPath()); err == nil && len(b) > 0 {
		return string(b), nil
	}
	buf := make([]byte, TokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("сгенерировать токен: %w", err)
	}
	tok := hex.EncodeToString(buf)
	if err := os.WriteFile(c.TokenPath(), []byte(tok), TokenFilePerm); err != nil {
		return "", fmt.Errorf("записать токен: %w", err)
	}
	return tok, nil
}

// WithinRoots проверяет, что путь лежит внутри разрешённых корней (§17).
// Пустой список корней = запрещено всё, кроме DataDir.
func (c *Config) WithinRoots(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	roots := append([]string{c.DataDir}, c.Roots...)
	for _, r := range roots {
		ra, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		// Внутри корня — если относительный путь не начинается с «..».
		// (Прежняя проверка rel[:3] паниковала на именах из двух символов
		// и отвергала односимвольные.)
		rel, err := filepath.Rel(ra, abs)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
