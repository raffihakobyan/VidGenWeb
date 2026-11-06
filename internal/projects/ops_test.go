package projects

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vidgen-web/internal/timeline"
)

func T(ticks int64) timeline.Time { return timeline.At(ticks, 60000) }

// testDoc: seq-1: v1 [A 0..10s][B 10s..20s], a1 [M 0..10s группа g1 + A].
// Исходники: a1=30с, b1=30с, m1=30с.
func testDoc() *Document {
	mk := func(id, name string, start, dur, srcIn int64, asset, group string) Clip {
		return Clip{ID: id, Kind: ClipVideo, Name: name,
			Range:    timeline.Range{Start: T(start), Dur: T(dur)},
			SourceIn: T(srcIn), Speed: "1/1", AssetID: asset, LinkGroup: group,
			Opacity: 1, Gain: 1}
	}
	doc := &Document{Version: 1, Project: Project{ID: "p", Name: "t"}}
	doc.Sequences = []Sequence{{
		ID: "seq", Name: "s",
		Tracks: []Track{
			{ID: "v1", Kind: TrackVideo, Name: "V1", Clips: []Clip{
				mk("A", "A", 0, 600_000, 0, "a1", "g1"),
				mk("B", "B", 600_000, 600_000, 60_000, "b1", ""),
			}},
			{ID: "a1", Kind: TrackAudio, Name: "A1", Clips: []Clip{
				{ID: "M", Kind: ClipAudio, Name: "M",
					Range:    timeline.Range{Start: T(0), Dur: T(600_000)},
					SourceIn: T(0), Speed: "1/1", AssetID: "m1", LinkGroup: "g1",
					Opacity: 1, Gain: 1},
			}},
		},
	}}
	return doc
}

func testResolver() Resolver {
	dur := T(1_800_000) // 30 с
	return func(assetID string) (MediaInfo, bool) {
		switch assetID {
		case "img1":
			return MediaInfo{Kind: "image"}, true
		case "a1", "b1", "m1":
			return MediaInfo{Kind: "video", Dur: dur, HasDur: true}, true
		}
		return MediaInfo{}, false
	}
}

func clipOf(t *testing.T, doc *Document, id string) *Clip {
	t.Helper()
	c := findClip(doc, "seq", id)
	if c == nil {
		t.Fatalf("клип %s не найден", id)
	}
	return c
}

func TestSplit(t *testing.T) {
	doc := testDoc()
	if err := OpSplit(doc, "seq", "A", T(300_000)); err != nil {
		t.Fatalf("split: %s", err)
	}
	a := clipOf(t, doc, "A")
	if bt(a.Range.Dur) != 300_000 {
		t.Fatalf("левая длина %d", bt(a.Range.Dur))
	}
	tr := findTrack(doc, "seq", "v1")
	if len(tr.Clips) != 3 {
		t.Fatalf("клипов %d", len(tr.Clips))
	}
	right := tr.Clips[1]
	if bt(right.Range.Start) != 300_000 || bt(right.Range.Dur) != 300_000 {
		t.Fatalf("правая [%d +%d]", bt(right.Range.Start), bt(right.Range.Dur))
	}
	if bt(right.SourceIn) != 300_000 {
		t.Fatalf("правый sourceIn %d", bt(right.SourceIn))
	}
	if right.LinkGroup != "g1" {
		t.Fatal("группа не сохранилась на правой половине")
	}
}

func TestSplitErrors(t *testing.T) {
	doc := testDoc()
	if err := OpSplit(doc, "seq", "A", T(900_000)); err == nil {
		t.Fatal("ожидалась ошибка: точка вне клипа")
	}
	if err := OpSplit(doc, "seq", "A", T(100)); err == nil {
		t.Fatal("ожидалась ошибка: близко к краю")
	}
}

func TestSplitKeyframes(t *testing.T) {
	doc := testDoc()
	a := clipOf(t, doc, "A")
	a.Keyframes = []Keyframe{
		{Path: "opacity", At: T(100_000), Value: 1, Interp: InterpLinear},
		{Path: "opacity", At: T(400_000), Value: 0, Interp: InterpLinear},
	}
	if err := OpSplit(doc, "seq", "A", T(300_000)); err != nil {
		t.Fatal(err)
	}
	if len(clipOf(t, doc, "A").Keyframes) != 1 {
		t.Fatal("левый должен держать 1 ключ")
	}
	right := findTrack(doc, "seq", "v1").Clips[1]
	if len(right.Keyframes) != 1 || bt(right.Keyframes[0].At) != 100_000 {
		t.Fatalf("правый ключ: %+v", right.Keyframes)
	}
}

func TestSplitAll(t *testing.T) {
	doc := testDoc()
	n, err := OpSplitAll(doc, "seq", T(300_000))
	if err != nil || n != 2 {
		t.Fatalf("splitAll: n=%d err=%v", n, err)
	}
	// B начинается на 600_000: разрез на стыке 600_000 не режет (нужен отступ).
	if _, err := OpSplitAll(doc, "seq", T(600_000)); err == nil {
		t.Fatal("ожидалась ошибка: стык без отступа")
	}
}

func TestTrimTail(t *testing.T) {
	doc := testDoc()
	// A упирается в B: +100 сдвига быть не может, clamp к 0 → ошибка.
	if err := OpTrim(doc, "seq", "A", "tail", 100_000, testResolver()); err == nil {
		t.Fatal("ожидалась ошибка: сосед мешает")
	}
	// Укоротить A на 1 с.
	if err := OpTrim(doc, "seq", "A", "tail", -60_000, testResolver()); err != nil {
		t.Fatalf("trim: %s", err)
	}
	// Группа: M тоже урезался.
	if bt(clipOf(t, doc, "A").Range.Dur) != 540_000 || bt(clipOf(t, doc, "M").Range.Dur) != 540_000 {
		t.Fatal("группа тримится не вместе")
	}
}

func TestTrimHead(t *testing.T) {
	doc := testDoc()
	// B: старт позже на 1 с, sourceIn вырос.
	if err := OpTrim(doc, "seq", "B", "head", 60_000, testResolver()); err != nil {
		t.Fatalf("trim head: %s", err)
	}
	b := clipOf(t, doc, "B")
	if bt(b.Range.Start) != 660_000 || bt(b.Range.Dur) != 540_000 || bt(b.SourceIn) != 120_000 {
		t.Fatalf("B: start=%d dur=%d src=%d", bt(b.Range.Start), bt(b.Range.Dur), bt(b.SourceIn))
	}
	// Расширить B раньше стыка — clamp к стыку (частично).
	if err := OpTrim(doc, "seq", "B", "head", -600_000, testResolver()); err != nil {
		t.Fatalf("clamp trim: %s", err)
	}
	if bt(clipOf(t, doc, "B").Range.Start) != 600_000 {
		t.Fatalf("clamp должен упереться в A: %d", bt(clipOf(t, doc, "B").Range.Start))
	}
}

func TestRoll(t *testing.T) {
	doc := testDoc()
	if err := OpRoll(doc, "seq", "A", 60_000, testResolver()); err != nil {
		t.Fatalf("roll: %s", err)
	}
	a, b := clipOf(t, doc, "A"), clipOf(t, doc, "B")
	if bt(a.Range.Dur) != 660_000 || bt(b.Range.Start) != 660_000 ||
		bt(b.Range.Dur) != 540_000 || bt(b.SourceIn) != 120_000 {
		t.Fatal("стык не туда")
	}
	// M (группа A) roll не трогает — roll точечный.
	if bt(clipOf(t, doc, "M").Range.Dur) != 600_000 {
		t.Fatal("roll задел группу")
	}
}

func TestRollGap(t *testing.T) {
	doc := testDoc()
	// Отодвинуть B — появится пустота.
	if err := OpMove(doc, "seq", "B", T(900_000), "", "overwrite"); err != nil {
		t.Fatal(err)
	}
	if err := OpRoll(doc, "seq", "A", 10_000, testResolver()); err == nil {
		t.Fatal("ожидалась ошибка: между клипами пустота")
	}
}

func TestSlip(t *testing.T) {
	doc := testDoc()
	if err := OpSlip(doc, "seq", "B", 60_000, testResolver()); err != nil {
		t.Fatalf("slip: %s", err)
	}
	b := clipOf(t, doc, "B")
	if bt(b.SourceIn) != 120_000 || bt(b.Range.Start) != 600_000 {
		t.Fatal("slip двигает не то")
	}
	// За край исходника (30 с).
	if err := OpSlip(doc, "seq", "B", 1_800_000, testResolver()); err != nil {
		t.Fatalf("slip clamp: %s", err)
	}
	b = clipOf(t, doc, "B")
	if bt(b.SourceIn)+bt(b.Range.Dur) != 1_800_000 {
		t.Fatalf("slip должен упереться в край исходника: src=%d", bt(b.SourceIn))
	}
}

func TestSlipImage(t *testing.T) {
	doc := testDoc()
	tr := findTrack(doc, "seq", "v1")
	tr.Clips = append(tr.Clips, Clip{ID: "IMG", Kind: ClipImage, Name: "img",
		Range:    timeline.Range{Start: T(1_200_000), Dur: T(180_000)},
		SourceIn: T(0), Speed: "1/1", AssetID: "img1"})
	if err := OpSlip(doc, "seq", "IMG", 10_000, testResolver()); err == nil {
		t.Fatal("ожидалась ошибка: у картинки нечего двигать")
	}
}

func TestSlide(t *testing.T) {
	doc := testDoc()
	// Нужны трое вплотную: A B + C следом.
	tr := findTrack(doc, "seq", "v1")
	tr.Clips = append(tr.Clips, Clip{ID: "C", Kind: ClipVideo, Name: "C",
		Range:    timeline.Range{Start: T(1_200_000), Dur: T(600_000)},
		SourceIn: T(0), Speed: "1/1", AssetID: "b1"})
	if err := OpSlide(doc, "seq", "B", 60_000, testResolver()); err != nil {
		t.Fatalf("slide: %s", err)
	}
	a, b, c := clipOf(t, doc, "A"), clipOf(t, doc, "B"), clipOf(t, doc, "C")
	if bt(b.Range.Start) != 660_000 || bt(b.SourceIn) != 60_000 {
		t.Fatalf("B: start=%d src=%d", bt(b.Range.Start), bt(b.SourceIn))
	}
	if bt(a.Range.Dur) != 660_000 {
		t.Fatalf("A dur=%d", bt(a.Range.Dur))
	}
	if bt(c.Range.Start) != 1_260_000 || bt(c.Range.Dur) != 540_000 || bt(c.SourceIn) != 60_000 {
		t.Fatalf("C: start=%d dur=%d src=%d", bt(c.Range.Start), bt(c.Range.Dur), bt(c.SourceIn))
	}
}

func TestMove(t *testing.T) {
	doc := testDoc()
	// B поверх A — ошибка.
	if err := OpMove(doc, "seq", "B", T(300_000), "", "overwrite"); err == nil {
		t.Fatal("ожидалась ошибка: место занято")
	}
	// B в конец.
	if err := OpMove(doc, "seq", "B", T(1_200_000), "", "overwrite"); err != nil {
		t.Fatalf("move: %s", err)
	}
	if bt(clipOf(t, doc, "B").Range.Start) != 1_200_000 {
		t.Fatal("B не уехал")
	}
	// Видео на аудиодорожку — ошибка.
	if err := OpMove(doc, "seq", "B", T(0), "a1", "overwrite"); err == nil {
		t.Fatal("ожидалась ошибка: вид дорожки")
	}
}

func TestMoveInsert(t *testing.T) {
	doc := testDoc()
	// B в начало с раздвигом: A уедет на 10 с.
	if err := OpMove(doc, "seq", "B", T(0), "", "insert"); err != nil {
		t.Fatalf("insert move: %s", err)
	}
	if bt(clipOf(t, doc, "B").Range.Start) != 0 || bt(clipOf(t, doc, "A").Range.Start) != 600_000 {
		t.Fatalf("A=%d B=%d", bt(clipOf(t, doc, "A").Range.Start), bt(clipOf(t, doc, "B").Range.Start))
	}
}

func TestGroupMove(t *testing.T) {
	doc := testDoc()
	// A+M (g1) двигаются вместе.
	if err := OpMove(doc, "seq", "A", T(1_200_000), "", "overwrite"); err != nil {
		t.Fatalf("group move: %s", err)
	}
	if bt(clipOf(t, doc, "A").Range.Start) != 1_200_000 || bt(clipOf(t, doc, "M").Range.Start) != 1_200_000 {
		t.Fatal("группа не вместе")
	}
}

func TestInsert(t *testing.T) {
	doc := testDoc()
	c := Clip{ID: "X", Kind: ClipVideo, Name: "X",
		Range:    timeline.Range{Start: T(300_000), Dur: T(60_000)},
		SourceIn: T(0), Speed: "1/1"}
	if err := OpInsert(doc, "seq", "v1", c, "overwrite"); err == nil {
		t.Fatal("ожидалась ошибка: место занято")
	}
	if err := OpInsert(doc, "seq", "v1", c, "insert"); err != nil {
		t.Fatalf("insert: %s", err)
	}
	// insert режет клип под точкой: A → [0..5с] + [5с..10с→сдвиг], X в стык.
	tr := findTrack(doc, "seq", "v1")
	if len(tr.Clips) != 4 {
		t.Fatalf("клипов %d, ждали 4 (A разрезан + X)", len(tr.Clips))
	}
	x := clipOf(t, doc, "X")
	if bt(x.Range.Start) != 300_000 {
		t.Fatalf("X start=%d", bt(x.Range.Start))
	}
	// Наложений быть не должно.
	for i := 1; i < len(tr.Clips); i++ {
		prevEnd := bt(tr.Clips[i-1].Range.Start) + bt(tr.Clips[i-1].Range.Dur)
		if bt(tr.Clips[i].Range.Start) < prevEnd {
			t.Fatalf("наложение: %s и %s", tr.Clips[i-1].ID, tr.Clips[i].ID)
		}
	}
}

func TestLocked(t *testing.T) {
	doc := testDoc()
	findTrack(doc, "seq", "v1").Locked = true
	if err := OpSplit(doc, "seq", "A", T(300_000)); err == nil {
		t.Fatal("ожидалась ошибка: дорожка заперта")
	}
	if err := OpTrim(doc, "seq", "A", "tail", -60_000, testResolver()); err == nil {
		t.Fatal("ожидалась ошибка: дорожка заперта")
	}
	if err := OpMove(doc, "seq", "A", T(1_200_000), "", "overwrite"); err == nil {
		t.Fatal("ожидалась ошибка: дорожка заперта")
	}
}

func TestClipAddText(t *testing.T) {
	doc := testDoc()
	doc.Sequences[0].Tracks = append(doc.Sequences[0].Tracks,
		Track{ID: "s1", Kind: TrackSubtitle, Name: "S", Clips: []Clip{}})
	add := commands["clip.add"]
	if add == nil {
		t.Fatal("команда clip.add не зарегистрирована")
	}
	err := add(&Service{}, doc, map[string]any{
		"sequenceId": "seq", "trackId": "s1", "kind": "text",
		"name": "заголовок", "text": "Привет", "atTicks": float64(60_000),
		"durTicks": float64(180_000), "mode": "insert",
	})
	if err != nil {
		t.Fatalf("clip.add: %s", err)
	}
	found := false
	for _, c := range findTrack(doc, "seq", "s1").Clips {
		if c.Text == "Привет" && c.Kind == ClipText && bt(c.Range.Start) == 60_000 {
			found = true
		}
	}
	if !found {
		t.Fatal("текстовый клип не вставлен или текст потерян")
	}
}

func TestProjectSetBackground(t *testing.T) {
	doc := testDoc()
	setBg := commands["project.setBackground"]
	if setBg == nil {
		t.Fatal("команда project.setBackground не зарегистрирована")
	}
	if err := setBg(&Service{}, doc, map[string]any{"color": "ff0000"}); err != nil {
		t.Fatalf("set: %s", err)
	}
	if doc.Project.Background != "FF0000" {
		t.Fatalf("background=%q", doc.Project.Background)
	}
	if err := setBg(&Service{}, doc, map[string]any{"color": "#00ff00"}); err != nil {
		t.Fatalf("set #: %s", err)
	}
	if doc.Project.Background != "00FF00" {
		t.Fatalf("background=%q", doc.Project.Background)
	}
	if err := setBg(&Service{}, doc, map[string]any{"color": "nope"}); err == nil {
		t.Fatal("ждали ошибку на мусор")
	}
	if err := setBg(&Service{}, doc, map[string]any{"color": ""}); err != nil {
		t.Fatalf("clear: %s", err)
	}
	if doc.Project.Background != "" {
		t.Fatalf("background=%q", doc.Project.Background)
	}
}

func TestTrackRemoveRename(t *testing.T) {
	doc := testDoc()
	add := commands["track.add"]
	rm := commands["track.remove"]
	ren := commands["track.rename"]
	mute := commands["track.setMuted"]
	lock := commands["track.setLocked"]

	// Добавить под а1.
	if err := add(&Service{}, doc, map[string]any{
		"sequenceId": "seq", "kind": "audio", "name": "A2", "id": "a2", "atIndex": float64(1),
	}); err != nil {
		t.Fatalf("add: %s", err)
	}
	trs := doc.Sequences[0].Tracks
	if len(trs) != 3 || trs[1].ID != "a2" {
		t.Fatalf("atIndex: %+v", trs)
	}

	// Bulk mute: a1+a2.
	if err := mute(&Service{}, doc, map[string]any{
		"sequenceId": "seq", "trackIds": []any{"a1", "a2"}, "muted": true,
	}); err != nil {
		t.Fatalf("mute: %s", err)
	}
	if !doc.Sequences[0].Tracks[1].Muted || !doc.Sequences[0].Tracks[2].Muted {
		t.Fatal("bulk mute")
	}

	// Bulk lock.
	if err := lock(&Service{}, doc, map[string]any{
		"sequenceId": "seq", "trackIds": []any{"a1", "a2"}, "locked": true,
	}); err != nil {
		t.Fatalf("lock: %s", err)
	}
	if !doc.Sequences[0].Tracks[1].Locked || !doc.Sequences[0].Tracks[2].Locked {
		t.Fatal("bulk lock")
	}

	// Rename.
	if err := ren(&Service{}, doc, map[string]any{
		"sequenceId": "seq", "trackId": "a2", "name": "Голос",
	}); err != nil {
		t.Fatalf("rename: %s", err)
	}
	if findTrack(doc, "seq", "a2").Name != "Голос" {
		t.Fatal("rename")
	}

	// Remove a2 (+ клипы).
	if err := rm(&Service{}, doc, map[string]any{
		"sequenceId": "seq", "trackIds": []any{"a2"},
	}); err != nil {
		t.Fatalf("remove: %s", err)
	}
	if len(doc.Sequences[0].Tracks) != 2 || findTrack(doc, "seq", "a2") != nil {
		t.Fatalf("remove: %+v", doc.Sequences[0].Tracks)
	}

	// Пустой список — ошибка.
	if err := rm(&Service{}, doc, map[string]any{"sequenceId": "seq"}); err == nil {
		t.Fatal("remove без ids")
	}
}

func TestSubtitleImportReplace(t *testing.T) {
	doc := testDoc()
	imp := commands["subtitle.import"]
	seg := func(start, dur int64, text string) map[string]any {
		return map[string]any{"startTicks": float64(start), "durTicks": float64(dur), "text": text}
	}
	// Первая расшифровка: две реплики + ручная реплика далеко справа.
	if err := imp(&Service{}, doc, map[string]any{"sequenceId": "seq", "mode": "replace",
		"segments": []any{seg(0, 60_000, "old1"), seg(90_000, 30_000, "old2"), seg(600_000, 60_000, "keep")},
	}); err != nil {
		t.Fatalf("import: %s", err)
	}
	// Повтор по окну клипа 0..3с: старое в окне уходит, остальное на месте.
	if err := imp(&Service{}, doc, map[string]any{"sequenceId": "seq", "mode": "replace",
		"ranges":   []any{map[string]any{"startTicks": float64(0), "durTicks": float64(180_000)}},
		"segments": []any{seg(6_000, 120_000, "new")},
	}); err != nil {
		t.Fatalf("replace: %s", err)
	}
	subs := doc.Sequences[0].Tracks[2].Clips
	if len(subs) != 2 || subs[0].Text != "new" || subs[1].Text != "keep" {
		t.Fatalf("реплики после замены: %+v", subs)
	}
	if bt(subs[0].Range.Start) != 6_000 || bt(subs[1].Range.Start) != 600_000 {
		t.Fatalf("тайминги сдвинулись: %d %d", bt(subs[0].Range.Start), bt(subs[1].Range.Start))
	}
	// Запертая дорожка — отказ.
	doc.Sequences[0].Tracks[2].Locked = true
	if err := imp(&Service{}, doc, map[string]any{"sequenceId": "seq", "mode": "replace",
		"segments": []any{seg(0, 60_000, "x")},
	}); err == nil {
		t.Fatal("запертая дорожка приняла замену")
	}
}

// Команда, упавшая на полпути, не оставляет след в документе.
func TestApplyCommandFailureRestores(t *testing.T) {
	s := NewService(t.TempDir(), slog.Default())
	o, err := s.Create("t", 640, 480, 30)
	if err != nil {
		t.Fatal(err)
	}
	seqID := o.Doc.Sequences[0].ID
	_, err = s.ApplyCommand(o.ID, "subtitle.import", map[string]any{"sequenceId": seqID,
		"segments": []any{
			map[string]any{"startTicks": float64(0), "durTicks": float64(60_000), "text": "ok"},
			map[string]any{"startTicks": float64(60_000), "durTicks": float64(1), "text": "короче кадра"},
		}})
	if err == nil {
		t.Fatal("битая реплика принята")
	}
	got, _ := s.Get(o.ID)
	for _, tr := range got.Doc.Sequences[0].Tracks {
		if tr.Kind == TrackSubtitle && len(tr.Clips) != 0 {
			t.Fatalf("после отказа остались реплики: %+v", tr.Clips)
		}
	}
}

// id приходит из URL: путь наружу из корня проектов не открывается и не удаляется.
func TestProjectIDStaysInRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "victim.vidgenproj")
	if err := Save(outside, NewDocument("victim", "v", 640, 480, 30), &Meta{Name: "v"}); err != nil {
		t.Fatal(err)
	}
	s := NewService(root, slog.Default())
	rel, _ := filepath.Rel(root, strings.TrimSuffix(outside, ".vidgenproj"))
	for _, id := range []string{outside, strings.TrimSuffix(outside, ".vidgenproj"), rel, "..", ""} {
		if _, err := s.Open(id); err == nil {
			t.Fatalf("открылся проект вне корня: %q", id)
		}
		if err := s.Delete(id); err == nil {
			t.Fatalf("удалён проект вне корня: %q", id)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("проект вне корня пострадал: %s", err)
	}
}

// Скопированный пакет живёт под именем своей папки: правки оригинала
// не утекают в копию.
func TestProjectCopyKeyedByFolder(t *testing.T) {
	root := t.TempDir()
	s := NewService(root, slog.Default())
	o, err := s.Create("orig", 640, 480, 30)
	if err != nil {
		t.Fatal(err)
	}
	doc, meta, err := Load(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(filepath.Join(root, "copy.vidgenproj"), doc, meta); err != nil {
		t.Fatal(err)
	}
	s2 := NewService(root, slog.Default()) // как после перезапуска
	if _, err := s2.Open("copy"); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.ApplyCommand("copy", "project.rename", map[string]any{"name": "копия"}); err != nil {
		t.Fatalf("команда на копии: %s", err)
	}
	if _, err := s2.ApplyCommand(o.ID, "project.rename", map[string]any{"name": "оригинал"}); err != nil {
		t.Fatalf("команда на оригинале: %s", err)
	}
	a, _, _ := Load(o.Dir)
	b, _, _ := Load(filepath.Join(root, "copy.vidgenproj"))
	if a.Project.Name != "оригинал" || b.Project.Name != "копия" {
		t.Fatalf("правки перепутались: оригинал=%q копия=%q", a.Project.Name, b.Project.Name)
	}
}

// Отклонённая и пустая команда не стирают redo; наружу уходит копия документа.
func TestRedoSurvivesRejectedCommand(t *testing.T) {
	s := NewService(t.TempDir(), slog.Default())
	o, _ := s.Create("t", 640, 480, 30)
	if _, err := s.ApplyCommand(o.ID, "project.rename", map[string]any{"name": "второе"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyCommand(o.ID, "clip.remove", map[string]any{"sequenceId": "seq-1", "clipId": "нет"}); err == nil {
		t.Fatal("несуществующий клип удалён")
	}
	if _, err := s.ApplyCommand(o.ID, "project.rename", map[string]any{"name": "t"}); err != nil { // без изменений
		t.Fatal(err)
	}
	doc, err := s.Redo(o.ID)
	if err != nil || doc.Project.Name != "второе" {
		t.Fatalf("redo потерян: %v %v", doc, err)
	}
	doc.Project.Name = "испорчено снаружи"
	if got, _ := s.Get(o.ID); got.Doc.Project.Name != "второе" {
		t.Fatalf("наружу отдан живой документ: %q", got.Doc.Project.Name)
	}
}

// envAt — значение огибающей в точке (линейная интерполяция, как в рендере).
func envAt(env []EnvelopePoint, tick int64) float64 {
	for i := 1; i < len(env); i++ {
		a, b := bt(env[i-1].At), bt(env[i].At)
		if tick >= a && tick <= b {
			if b == a {
				return env[i].Value
			}
			k := float64(tick-a) / float64(b-a)
			return env[i-1].Value + (env[i].Value-env[i-1].Value)*k
		}
	}
	return env[len(env)-1].Value
}

// Музыка под голосом держит глубину весь отрезок речи, а не «растёт» к его концу.
func TestDuckEnvelopeHoldsUnderVoice(t *testing.T) {
	const depth = 0.25
	env := duckEnvelope([]duckSpan{{120_000, 300_000}}, 0, 600_000, depth, 9_000, 24_000)
	for _, c := range []struct {
		tick int64
		want float64
	}{{60_000, 1}, {110_000, 1}, {120_000, depth}, {210_000, depth}, {299_000, depth}, {324_000, 1}, {500_000, 1}} {
		if got := envAt(env, c.tick); got < c.want-0.01 || got > c.want+0.01 {
			t.Errorf("на %d: %.2f, ждали %.2f (огибающая %+v)", c.tick, got, c.want, env)
		}
	}
	// Реплики встык и с короткой паузой — один провал без всплесков.
	env = duckEnvelope([]duckSpan{{0, 180_000}, {180_000, 360_000}, {370_000, 540_000}}, 0, 600_000, depth, 9_000, 24_000)
	for _, tick := range []int64{0, 90_000, 180_000, 270_000, 365_000, 450_000, 539_000} {
		if got := envAt(env, tick); got > depth+0.01 {
			t.Errorf("на %d музыка громче голоса: %.2f (огибающая %+v)", tick, got, env)
		}
	}
	if got := envAt(env, 600_000); got < 0.99 {
		t.Errorf("после речи музыка не вернулась: %.2f", got)
	}
}

// Вставка у самого края клипа встаёт вплотную, а не поверх него.
func TestInsertNearEdgeDoesNotOverlap(t *testing.T) {
	doc := testDoc()
	c := Clip{ID: "N", Kind: ClipVideo, Name: "N", AssetID: "n1", Speed: "1/1", Opacity: 1, Gain: 1,
		Range: timeline.Range{Start: T(600_600), Dur: T(180_000)}, SourceIn: T(0)}
	if err := OpInsert(doc, "seq", "v1", c, "insert"); err != nil {
		t.Fatal(err)
	}
	clips := doc.Sequences[0].Tracks[0].Clips
	for i := 1; i < len(clips); i++ {
		prevEnd := bt(clips[i-1].Range.Start) + bt(clips[i-1].Range.Dur)
		if bt(clips[i].Range.Start) < prevEnd {
			t.Fatalf("клипы пересеклись: %s [%d..] начинается раньше конца %s (%d)",
				clips[i].ID, bt(clips[i].Range.Start), clips[i-1].ID, prevEnd)
		}
	}
}

// Разрез не размножает фейды и переход входа по обе стороны.
func TestSplitKeepsFadesOnOuterEdges(t *testing.T) {
	doc := testDoc()
	c := &doc.Sequences[0].Tracks[0].Clips[1] // B: 10с..20с
	c.FadeInTicks, c.FadeOutTicks = 60_000, 60_000
	c.Transition = &Transition{Type: "dissolve", DurTicks: 30_000}
	if err := OpSplit(doc, "seq", "B", T(900_000)); err != nil {
		t.Fatal(err)
	}
	l, r := doc.Sequences[0].Tracks[0].Clips[1], doc.Sequences[0].Tracks[0].Clips[2]
	if l.FadeInTicks != 60_000 || l.FadeOutTicks != 0 || l.Transition == nil {
		t.Fatalf("левая половина: %+v", l)
	}
	if r.FadeInTicks != 0 || r.FadeOutTicks != 60_000 || r.Transition != nil {
		t.Fatalf("правая половина: %+v", r)
	}
}

// Оформление субтитров: поля ставятся, null сбрасывает, мусор отвергается.
func TestSubStyleLook(t *testing.T) {
	doc := testDoc()
	set := commands["seq.setSubStyle"]
	if err := set(&Service{}, doc, map[string]any{"sequenceId": "seq", "uppercase": true, "posY": 0.7,
		"wordsPerScreen": float64(3),
		"box":            map[string]any{"color": "#101010", "opacity": 0.6, "radius": float64(24), "padX": float64(20), "padY": float64(10)},
		"active":         map[string]any{"mode": "box", "boxColor": "ffe600", "effect": "pop", "scale": 1.3},
	}); err != nil {
		t.Fatal(err)
	}
	st := doc.Sequences[0].Subtitle
	if !st.Uppercase || st.PosY == nil || *st.PosY != 0.7 || st.WordsPerScreen != 3 ||
		st.Box == nil || st.Box.Color != "101010" || st.Box.Radius != 24 ||
		st.Active == nil || st.Active.BoxColor != "FFE600" || st.Active.Effect != "pop" {
		t.Fatalf("стиль: %+v box=%+v active=%+v", st, st.Box, st.Active)
	}
	if err := set(&Service{}, doc, map[string]any{"sequenceId": "seq", "posY": nil, "box": nil}); err != nil {
		t.Fatal(err)
	}
	if st.PosY != nil || st.Box != nil || st.Active == nil {
		t.Fatalf("сброс: posY=%v box=%v active=%v", st.PosY, st.Box, st.Active)
	}
	for _, bad := range []map[string]any{
		{"active": map[string]any{"effect": "spin"}},
		{"box": map[string]any{"color": "red; drawtext"}},
		{"posX": 2.0},
	} {
		bad["sequenceId"] = "seq"
		if err := set(&Service{}, doc, bad); err == nil {
			t.Fatalf("принято: %v", bad)
		}
	}
	// replace: стиль целиком — прежние поля не остаются.
	if err := set(&Service{}, doc, map[string]any{"sequenceId": "seq", "replace": true, "sizePx": float64(70)}); err != nil {
		t.Fatal(err)
	}
	if st := doc.Sequences[0].Subtitle; st.Uppercase || st.Active != nil || st.SizePx != 70 {
		t.Fatalf("replace оставил старое: %+v", st)
	}
}

// Личная правка слова переживает исправление опечатки и сбрасывается,
// когда слов стало другое число; разрез делит текст реплики по времени.
func TestCueWords(t *testing.T) {
	doc := testDoc()
	doc.Sequences[0].Tracks = append(doc.Sequences[0].Tracks, Track{ID: "s1", Kind: TrackSubtitle, Clips: []Clip{{
		ID: "C", Kind: ClipSubtitle, Text: "раз два три четыре", Speed: "1/1",
		Range: timeline.Range{Start: T(0), Dur: T(240_000)}, SourceIn: T(0)}}})
	cue := func() *Clip { return findClip(doc, "seq", "C") }
	if ws := CueWordsOf(cue()); len(ws) != 4 || ws[0].Start != 0 || ws[3].Start+ws[3].Dur != 240_000 {
		t.Fatalf("раскладка по времени: %+v", ws)
	}
	setWord := commands["subtitle.setWord"]
	if err := setWord(&Service{}, doc, map[string]any{"sequenceId": "seq", "clipId": "C",
		"index": float64(1), "scale": 1.5, "dy": -0.05, "color": "ff0000"}); err != nil {
		t.Fatal(err)
	}
	if w := cue().Words[1]; w.Scale != 1.5 || w.Dy != -0.05 || w.Color != "FF0000" {
		t.Fatalf("правка слова: %+v", w)
	}
	setText := commands["clip.setText"]
	_ = setText(&Service{}, doc, map[string]any{"sequenceId": "seq", "clipId": "C", "text": "раз ДВА три четыре"})
	if w := cue().Words; len(w) != 4 || w[1].Text != "ДВА" || w[1].Scale != 1.5 {
		t.Fatalf("после исправления опечатки правка потерялась: %+v", w)
	}
	if !cue().WordsAuto {
		t.Fatal("у реплики без своих таймингов слова должны быть помечены расчётными")
	}
	// Сброс единственной правки: хранить больше нечего.
	if err := setWord(&Service{}, doc, map[string]any{"sequenceId": "seq", "clipId": "C",
		"index": float64(1), "reset": true}); err != nil || cue().Words != nil || CueWordsOf(cue())[1].HasEdits() {
		t.Fatalf("сброс слова: %+v %v", cue().Words, err)
	}
	if err := setWord(&Service{}, doc, map[string]any{"sequenceId": "seq", "clipId": "C", "index": float64(9)}); err == nil {
		t.Fatal("несуществующее слово принято")
	}
	if err := OpSplit(doc, "seq", "C", T(120_000)); err != nil {
		t.Fatal(err)
	}
	subs := doc.Sequences[0].Tracks[2].Clips
	if len(subs) != 2 || subs[0].Text != "раз ДВА" || subs[1].Text != "три четыре" || CueWordsOf(&subs[1])[0].Start != 0 {
		t.Fatalf("разрез реплики: %q | %q (%+v)", subs[0].Text, subs[1].Text, subs[1].Words)
	}
	_ = setText(&Service{}, doc, map[string]any{"sequenceId": "seq", "clipId": subs[0].ID, "text": "одно"})
	if doc.Sequences[0].Tracks[2].Clips[0].Words != nil {
		t.Fatal("слова не сброшены при смене числа слов")
	}
}

// Серия правок одного слова (клавишу держат) — один шаг отмены;
// другое слово или другая команда начинают новый шаг.
func TestWordEditsMergeIntoOneUndo(t *testing.T) {
	s := NewService(t.TempDir(), slog.Default())
	o, _ := s.Create("t", 640, 480, 30)
	if _, err := s.ApplyCommand(o.ID, "subtitle.import", map[string]any{"sequenceId": "seq-1",
		"segments": []any{map[string]any{"startTicks": float64(0), "durTicks": float64(120_000), "text": "раз два"}}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(o.ID)
	clipID := got.Doc.Sequences[0].Tracks[2].Clips[0].ID
	word := func(index int, dy float64) {
		t.Helper()
		if _, err := s.ApplyCommand(o.ID, "subtitle.setWord", map[string]any{"sequenceId": "seq-1",
			"clipId": clipID, "index": float64(index), "dy": dy}); err != nil {
			t.Fatal(err)
		}
	}
	for _, dy := range []float64{-0.01, -0.02, -0.03} {
		word(0, dy)
	}
	word(1, 0.05)
	// Откат 1: второе слово. Откат 2: вся серия по первому слову разом.
	doc, _ := s.Undo(o.ID)
	if w := CueWordsOf(&doc.Sequences[0].Tracks[2].Clips[0]); w[0].Dy != -0.03 || w[1].Dy != 0 {
		t.Fatalf("после первого отката: %+v", w)
	}
	doc, _ = s.Undo(o.ID)
	if w := CueWordsOf(&doc.Sequences[0].Tracks[2].Clips[0]); w[0].Dy != 0 {
		t.Fatalf("серия правок не свернулась в один шаг: %+v", w)
	}
	doc, _ = s.Redo(o.ID)
	if w := CueWordsOf(&doc.Sequences[0].Tracks[2].Clips[0]); w[0].Dy != -0.03 {
		t.Fatalf("возврат серии: %+v", w)
	}
}

// Проект с нулевым масштабом времени (повреждённый файл) раньше ронял
// экспорт делением на ноль.
func TestNormalizeRepairsTimes(t *testing.T) {
	d := &Document{Sequences: []Sequence{{Tracks: []Track{{Clips: []Clip{
		{ID: "a", Range: timeline.Range{Start: timeline.Time{Ticks: 60000}, Dur: timeline.Time{Ticks: 120000}},
			Keyframes: []Keyframe{{Path: "opacity"}}, Envelope: []EnvelopePoint{{Value: 1}}},
		{ID: "empty", Range: timeline.Range{Start: timeline.At(0, 0), Dur: timeline.Time{}}},
		{ID: "neg", Range: timeline.Range{Start: timeline.Time{Ticks: -5, Timescale: 60000}, Dur: timeline.At(10, 0)}},
	}}}}}}
	d.Normalize()
	clips := d.Sequences[0].Tracks[0].Clips
	if len(clips) != 2 || clips[0].ID != "a" || clips[1].ID != "neg" {
		t.Fatalf("клип без длительности должен уйти: %+v", clips)
	}
	c := clips[0]
	for name, ts := range map[string]int32{
		"start": c.Range.Start.Timescale, "dur": c.Range.Dur.Timescale, "sourceIn": c.SourceIn.Timescale,
		"keyframe": c.Keyframes[0].At.Timescale, "envelope": c.Envelope[0].At.Timescale,
	} {
		if ts != timeline.BaseTimescale {
			t.Errorf("%s: масштаб %d", name, ts)
		}
	}
	if c.Range.End().Ticks != 180000 {
		t.Errorf("конец клипа %d", c.Range.End().Ticks)
	}
	if clips[1].Range.Start.Ticks != 0 {
		t.Errorf("отрицательное начало не исправлено: %d", clips[1].Range.Start.Ticks)
	}
}

// cueSvc — проект с одной репликой (со своими таймингами слов или без).
func cueSvc(t *testing.T, text string, dur int64, words []any) (*Service, string, string) {
	t.Helper()
	s := NewService(t.TempDir(), slog.Default())
	o, err := s.Create("t", 1080, 1920, 30)
	if err != nil {
		t.Fatal(err)
	}
	seg := map[string]any{"startTicks": float64(0), "durTicks": float64(dur), "text": text}
	if words != nil {
		seg["words"] = words
	}
	if _, err := s.ApplyCommand(o.ID, "subtitle.import", map[string]any{"sequenceId": "seq-1",
		"segments": []any{seg}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(o.ID)
	return s, o.ID, got.Doc.Sequences[0].Tracks[2].Clips[0].ID
}

func twoWords() []any {
	return []any{
		map[string]any{"text": "one", "start": float64(0), "dur": float64(30000)},
		map[string]any{"text": "two", "start": float64(30000), "dur": float64(30000)},
	}
}

// Личная правка слова у реплики без своих таймингов не «замораживает»
// расчётные: после изменения длины реплики слова делят новое время.
func TestWordEditKeepsTimingsLive(t *testing.T) {
	s, pid, cid := cueSvc(t, "a1 b2 c3 d4 e5 f6 g7 h8", 240000, nil)
	if _, err := s.ApplyCommand(pid, "subtitle.setWord", map[string]any{"sequenceId": "seq-1",
		"clipId": cid, "index": float64(0), "color": "FF0000"}); err != nil {
		t.Fatal(err)
	}
	doc, err := s.ApplyCommand(pid, "clip.trim", map[string]any{"sequenceId": "seq-1", "clipId": cid,
		"edge": "tail", "deltaTicks": float64(-120000)})
	if err != nil {
		t.Fatal(err)
	}
	c := &doc.Sequences[0].Tracks[2].Clips[0]
	words := CueWordsOf(c)
	if words[0].Color != "FF0000" {
		t.Errorf("правка слова потерялась: %+v", words[0])
	}
	for i, w := range words {
		if w.Start+w.Dur > c.Range.Dur.Ticks {
			t.Errorf("слово %d за концом реплики: start=%d dur=%d при длине %d", i, w.Start, w.Dur, c.Range.Dur.Ticks)
		}
	}
	// Сброс единственной правки — хранить нечего.
	doc, err = s.ApplyCommand(pid, "subtitle.setWord", map[string]any{"sequenceId": "seq-1",
		"clipId": cid, "index": float64(0), "reset": true})
	if err != nil {
		t.Fatal(err)
	}
	if c := doc.Sequences[0].Tracks[2].Clips[0]; len(c.Words) != 0 || c.WordsAuto {
		t.Errorf("после сброса слова остались: %+v auto=%v", c.Words, c.WordsAuto)
	}
}

// Разрез, после которого все слова остались с одной стороны: половины не
// делят один массив слов, и правка одной не портит другую.
func TestSplitDoesNotShareWords(t *testing.T) {
	s, pid, cid := cueSvc(t, "one two", 240000, twoWords())
	doc, err := s.ApplyCommand(pid, "clip.split", map[string]any{"sequenceId": "seq-1", "clipId": cid,
		"atTicks": float64(180000)})
	if err != nil {
		t.Fatal(err)
	}
	cl := doc.Sequences[0].Tracks[2].Clips
	if len(cl) != 2 || len(cl[0].Words) != 2 || len(cl[1].Words) != 0 {
		t.Fatalf("после разреза: %+v", cl)
	}
	doc, err = s.ApplyCommand(pid, "clip.trim", map[string]any{"sequenceId": "seq-1", "clipId": cl[1].ID,
		"edge": "head", "deltaTicks": float64(12000)})
	if err != nil {
		t.Fatal(err)
	}
	left := doc.Sequences[0].Tracks[2].Clips[0]
	if left.Words[0].Start != 0 || left.Words[1].Start != 30000 {
		t.Fatalf("трим правой половины сдвинул слова левой: %+v", left.Words)
	}
}

// Деление по CPS раздаёт частям их слова, а не слова всей реплики.
func TestSplitCPSDoesNotCopyAllWords(t *testing.T) {
	var words []any
	var text []string
	for i := 0; i < 6; i++ {
		words = append(words, map[string]any{"text": "слово", "start": float64(i * 10000), "dur": float64(10000)})
		text = append(text, "слово")
	}
	s, pid, cid := cueSvc(t, strings.Join(text, " "), 60000, words)
	if _, err := s.ApplyCommand(pid, "subtitle.setWord", map[string]any{"sequenceId": "seq-1",
		"clipId": cid, "index": float64(5), "color": "00FF00"}); err != nil {
		t.Fatal(err)
	}
	doc, err := s.ApplyCommand(pid, "subtitle.splitCPS", map[string]any{"sequenceId": "seq-1", "maxCPS": float64(10)})
	if err != nil {
		t.Fatal(err)
	}
	parts := doc.Sequences[0].Tracks[2].Clips
	if len(parts) < 2 {
		t.Fatalf("реплика не разделилась: %d", len(parts))
	}
	for i, c := range parts {
		n := len(strings.Fields(c.Text))
		if len(c.Words) != 0 && len(c.Words) != n {
			t.Errorf("часть %d: слов в тексте %d, сохранено %d", i, n, len(c.Words))
		}
	}
	// Личная правка последнего слова уехала в последнюю часть.
	last := CueWordsOf(&parts[len(parts)-1])
	if last[len(last)-1].Color != "00FF00" {
		t.Errorf("правка слова не дошла до своей части: %+v", last)
	}
	if first := CueWordsOf(&parts[0]); first[0].Color != "" {
		t.Errorf("чужая правка в первой части: %+v", first)
	}
}

// Пустая правка слова (ничего не изменила) не оставляет ключ склейки:
// следующая правка получает свою запись отмены, а не приклеивается к чужой.
func TestWordMergeNotAfterNoop(t *testing.T) {
	s, pid, cid := cueSvc(t, "one two", 240000, twoWords())
	if _, err := s.ApplyCommand(pid, "project.rename", map[string]any{"name": "новое имя"}); err != nil {
		t.Fatal(err)
	}
	set := func(dx float64) {
		if _, err := s.ApplyCommand(pid, "subtitle.setWord", map[string]any{"sequenceId": "seq-1", "clipId": cid,
			"index": float64(0), "scale": float64(1), "dx": dx, "dy": float64(0), "color": ""}); err != nil {
			t.Fatal(err)
		}
	}
	set(0)    // ничего не меняет
	set(0.05) // настоящая правка
	doc, err := s.Undo(pid)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Project.Name != "новое имя" {
		t.Fatalf("один откат снял и переименование: %q", doc.Project.Name)
	}
	if dx := CueWordsOf(&doc.Sequences[0].Tracks[2].Clips[0])[0].Dx; dx != 0 {
		t.Fatalf("правка слова не откатилась: dx=%v", dx)
	}
}
