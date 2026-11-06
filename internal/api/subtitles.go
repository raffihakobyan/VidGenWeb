package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"vidgen-web/internal/preview"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/subtitles"
)

// subtitleImport разбирает файл и вставляет реплики одной undo-единицей.
// Тело: {seqId?, trackId?, filename, content, mode?}.
func (s *Server) subtitleImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SeqID    string `json:"seqId"`
		TrackID  string `json:"trackId"`
		Filename string `json:"filename"`
		Content  string `json:"content"`
		Mode     string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Content == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно содержимое файла.", "Передайте {filename, content}.", "")
		return
	}
	segs, err := subtitles.Parse(body.Filename, body.Content)
	if err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "parse_failed",
			"Не разобрать субтитры: "+err.Error(), "Проверьте формат файла.", "")
		return
	}
	id := r.PathValue("id")
	o, err := s.projectsSvc.Open(id)
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	seqID := body.SeqID
	if seqID == "" {
		if len(o.Doc.Sequences) == 0 {
			s.writeErr(w, r, http.StatusConflict, "no_sequence",
				"В проекте нет секвенций.", "Создайте секвенцию.", "")
			return
		}
		seqID = o.Doc.Sequences[0].ID
	}
	// Реплики файла несут свои тайминги: по умолчанию ставим их ровно на
	// место (replace), а не раздвигаем соседей — раздвигание ломало тайминги
	// и рвало уже стоящие реплики. Перекрытия внутри файла снимаем заранее.
	mode := body.Mode
	if mode == "" {
		mode = "replace"
	}
	segs = subtitles.Untangle(segs, projects.MinClipBaseTicks)
	raw := make([]any, 0, len(segs))
	for _, sg := range segs {
		raw = append(raw, map[string]any{
			"startTicks": float64(sg.StartTicks), "durTicks": float64(sg.DurTicks), "text": sg.Text,
		})
	}
	doc, err := s.projectsSvc.ApplyCommand(id, "subtitle.import", map[string]any{
		"sequenceId": seqID, "trackId": body.TrackID, "mode": mode, "segments": raw,
	})
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"doc": doc, "imported": len(segs)})
}

// subtitleExport скачивает реплики: ?seqId=&format=srt|vtt|ass|csv.
func (s *Server) subtitleExport(w http.ResponseWriter, r *http.Request) {
	o, err := s.projectsSvc.Open(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	seq := seqByID(o.Doc, r.URL.Query().Get("seqId"))
	if seq == nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Секвенция не найдена.", "Обновите документ.", "")
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = "srt"
	}
	var segs []subtitles.Segment
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != projects.TrackSubtitle {
			continue
		}
		for _, c := range tr.Clips {
			if c.Kind != projects.ClipSubtitle && c.Kind != projects.ClipText {
				continue
			}
			sg := subtitles.Segment{
				StartTicks: c.Range.Start.Ticks * 60000 / int64(c.Range.Start.Timescale),
				DurTicks:   c.Range.Dur.Ticks * 60000 / int64(c.Range.Dur.Timescale),
				Text:       c.Text,
			}
			for _, w := range projects.CueWordsOf(&c) {
				sg.Words = append(sg.Words, subtitles.SegWord{Text: w.Text, StartTicks: w.Start, DurTicks: w.Dur})
			}
			segs = append(segs, sg)
		}
	}
	if len(segs) == 0 {
		s.writeErr(w, r, http.StatusNotFound, "empty",
			"Реплик нет.", "Добавьте субтитры или импортируйте файл.", "")
		return
	}
	var body, ctype, ext string
	switch format {
	case "srt":
		body, ctype, ext = subtitles.FormatSRT(segs), "text/plain", "srt"
	case "vtt":
		body, ctype, ext = subtitles.FormatVTT(segs), "text/vtt", "vtt"
	case "ass":
		st := subtitles.ASSStyle{Width: o.Doc.Project.Width, Height: o.Doc.Project.Height}
		if ss := seq.Subtitle; ss != nil {
			st.FontName, st.SizePx, st.Color = ss.FontName, ss.SizePx, ss.Color
			st.Outline, st.OutlineColor, st.MarginV = ss.OutlinePx(), ss.OutlineColor, ss.MarginV
			st.Uppercase, st.Bold, st.PosX, st.PosY = ss.Uppercase, ss.Bold, ss.PosX, ss.PosY
			st.WordsPerScreen = ss.WordsPerScreen
			if ss.Box != nil {
				st.BoxColor, st.BoxOpacity, st.BoxPad = ss.Box.Color, ss.Box.Opacity, ss.Box.PadY
				if st.BoxColor == "" {
					st.BoxColor = "000000"
				}
			}
			if a := ss.Active; a != nil {
				// Плашку слова ASS не умеет — выделяем цветом (слова или плашки).
				if a.Mode == "color" || a.Mode == "box" {
					st.ActiveColor = a.Color
					if st.ActiveColor == "" || a.Mode == "box" && a.BoxColor != "" {
						st.ActiveColor = a.BoxColor
					}
					if st.ActiveColor == "" {
						st.ActiveColor = "FFE600"
					}
				}
				if a.Effect == "zoom" {
					st.ActiveScale = a.Scale
					if st.ActiveScale <= 1 {
						st.ActiveScale = 1.2
					}
				}
			}
			// Имя шрифта для плеера: из выбранного файла, если имя не задано.
			if st.FontName == "" && ss.FontPath != "" {
				for _, f := range subtitles.ListFonts() {
					if f.Path == ss.FontPath {
						st.FontName = f.Name
						break
					}
				}
			}
		}
		body, ctype, ext = subtitles.FormatASS(segs, st), "text/plain", "ass"
	case "csv":
		body, ctype, ext = subtitles.FormatCSV(segs), "text/csv", "csv"
	default:
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Формат: srt, vtt, ass или csv.", "Укажите ?format=.", "")
		return
	}
	w.Header().Set("Content-Type", ctype+"; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"subs.%s\"", ext))
	_, _ = w.Write([]byte(body))
}

// subtitleGlyphs проверяет покрытие глифов: ?seqId= → {font, missing[]}.
func (s *Server) subtitleGlyphs(w http.ResponseWriter, r *http.Request) {
	o, err := s.projectsSvc.Open(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	seq := seqByID(o.Doc, r.URL.Query().Get("seqId"))
	if seq == nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Секвенция не найдена.", "Обновите документ.", "")
		return
	}
	var text strings.Builder
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != projects.TrackSubtitle {
			continue
		}
		for _, c := range tr.Clips {
			text.WriteString(c.Text)
			text.WriteString("\n")
		}
	}
	fontPath, warns, err := preview.ResolveFontFile(seq.Subtitle)
	if err != nil {
		s.writeErr(w, r, http.StatusConflict, "no_font",
			"Нет пригодного шрифта: "+err.Error(), "Укажите шрифт в стиле субтитров.", "")
		return
	}
	missing, err := subtitles.MissingGlyphsIn(text.String(), fontPath, preview.FallbackFontFile(fontPath))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не проверить глифы: "+err.Error(), "Выберите другой шрифт.", "")
		return
	}
	out := make([]string, 0, len(missing))
	for _, r := range missing {
		out = append(out, string(r))
	}
	if warns == nil {
		warns = []string{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"font": fontPath, "missing": out, "warnings": warns,
	})
}

// listFonts отдаёт шрифты системы с пометкой пригодности.
func (s *Server) listFonts(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		Usable   bool   `json:"usable"`
		Hy       bool   `json:"hy,omitempty"`       // есть армянские знаки
		Ru       bool   `json:"ru,omitempty"`       // кириллица
		En       bool   `json:"en,omitempty"`       // латиница
		Cyrillic bool   `json:"cyrillic,omitempty"` // знаки всех трёх языков
		Bold     bool   `json:"bold,omitempty"`     // есть настоящее жирное начертание
	}
	var out []item
	for _, f := range subtitles.ListFonts() {
		it := item{Name: f.Name, Path: f.Path}
		if subtitles.UsableFont(f.Path) {
			it.Usable = true
			it.Hy = subtitles.Covers(f.Path, "ԱաԲբ")
			it.Ru = subtitles.Covers(f.Path, "АаБбЁё")
			it.En = subtitles.Covers(f.Path, "AaBb")
			it.Cyrillic = it.Hy && it.Ru && it.En
			it.Bold = f.Bold != ""
		}
		out = append(out, it)
	}
	if out == nil {
		out = []item{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
