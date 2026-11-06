package api

import (
	"net/http"

	"vidgen-web/internal/fx"
)

// listFx отдаёт каталог эффектов и переходов (§16): интерфейс строит
// списки и ползунки по нему, а не по своей копии таблицы.
func (s *Server) listFx(w http.ResponseWriter, r *http.Request) {
	type param struct {
		Name    string  `json:"name"`
		Default float64 `json:"default"`
		Min     float64 `json:"min"`
		Max     float64 `json:"max"`
	}
	type effect struct {
		ID     string  `json:"id"`
		Params []param `json:"params"`
	}
	effects := make([]effect, 0, len(fx.List()))
	for _, id := range fx.List() {
		e, _ := fx.Lookup(id)
		ps := make([]param, 0, len(e.Params))
		for _, p := range e.Params {
			ps = append(ps, param{p.Name, p.Default, p.Min, p.Max})
		}
		effects = append(effects, effect{ID: id, Params: ps})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"effects": effects, "transitions": fx.Transitions})
}
