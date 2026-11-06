package preview

import (
	"os"
	"path/filepath"

	"vidgen-web/internal/projects"
	"vidgen-web/internal/subtitles"
)

// BuildASS собирает ASS из клипов-субтитров секвенции в окне [from, to).
// Время в ASS — относительно from. Возвращает путь к файлу ("", nil — пусто).
func BuildASS(seq *projects.Sequence, style *projects.SubStyle, width, height int, from, to int64, tmpDir string) (string, error) {
	var segs []subtitles.Segment
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != projects.TrackSubtitle || tr.Muted {
			continue
		}
		for _, c := range tr.Clips {
			if c.Kind != projects.ClipSubtitle && c.Kind != projects.ClipText {
				continue
			}
			s := bt(c.Range.Start)
			e := s + bt(c.Range.Dur)
			if e <= from || s >= to || c.Text == "" {
				continue
			}
			if s < from {
				s = from
			}
			if e > to {
				e = to
			}
			segs = append(segs, subtitles.Segment{
				StartTicks: s - from,
				DurTicks:   e - s,
				Text:       c.Text,
			})
		}
	}
	if len(segs) == 0 {
		return "", nil
	}
	st := subtitles.ASSStyle{Width: width, Height: height}
	if style != nil {
		st.FontName = style.FontName
		st.SizePx = style.SizePx
		st.Color = style.Color
		st.Outline = style.OutlinePx()
		st.OutlineColor = style.OutlineColor
		st.MarginV = style.MarginV
	}
	if st.FontName == "" {
		if style != nil && style.FontPath != "" {
			if fam, err := subtitles.FamilyName(style.FontPath); err == nil && fam != "" {
				st.FontName = fam
			}
		}
	}
	if st.FontName == "" {
		st.FontName = "Arial"
	}
	path := filepath.Join(tmpDir, "subs.ass")
	if err := os.WriteFile(path, []byte(subtitles.FormatASS(segs, st)), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
