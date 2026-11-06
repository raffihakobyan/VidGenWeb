// Package web — встроенная статика фронта (web/ → internal/web/dist).
// В dev-режиме dist может отсутствовать: тогда отдаём заглушку.
package web

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dist
var dist embed.FS

// TokenPlaceholder — метка в index.html, куда подставляется API-токен.
// Страница доступна только с localhost (§17), токен в ней — как сам доступ.
const TokenPlaceholder = "__VIDGEN_TOKEN__"

// Handler возвращает файловый сервер фронта (SPA: неизвестные пути → index.html).
// В index.html подставляется API-токен вместо TokenPlaceholder.
func Handler(token string) http.Handler {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "фронт не собран (internal/web/dist отсутствует)", http.StatusServiceUnavailable)
		})
	}
	fileServer := http.FileServer(http.FS(sub))
	serveIndex := func(w http.ResponseWriter, _ *http.Request) {
		raw, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "нет index.html во фронте", http.StatusInternalServerError)
			return
		}
		out := raw
		if token != "" {
			out = bytes.ReplaceAll(raw, []byte(TokenPlaceholder), []byte(token))
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(out)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := trimLeadingSlash(r.URL.Path)
		if p == "index.html" {
			serveIndex(w, r)
			return
		}
		// SPA-фолбэк: если файла нет — отдать index.html.
		if _, err := fs.Stat(sub, p); err != nil {
			serveIndex(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

func trimLeadingSlash(p string) string {
	for len(p) > 0 && p[0] == '/' {
		p = p[1:]
	}
	if p == "" {
		p = "index.html"
	}
	return p
}
