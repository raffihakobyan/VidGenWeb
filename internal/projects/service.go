package projects

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vidgen-web/internal/logx"
)

// Service — реестр проектов: создание, открытие, команды (undo-единицы).
type Service struct {
	mu   sync.Mutex
	root string
	open map[string]*Open
	log  *slog.Logger
	// Resolver отдаёт сведения об исходниках из библиотеки (ставит main).
	// Без него команды, которым нужна длительность исходника, консервативны.
	Resolver Resolver
}

// Open — открытый проект: документ + undo в памяти, запись — сразу на диск.
type Open struct {
	ID   string
	Dir  string
	Doc  *Document
	Meta *Meta
	Undo *UndoStack
	// Последняя «склеиваемая» команда: серия правок одного слова (клавишу
	// держат) — один шаг отмены, а не десяток.
	mergeKey string
	mergeAt  time.Time
}

// mergeWindow — сколько после команды следующая такая же ещё считается
// продолжением того же жеста.
const mergeWindow = 1500 * time.Millisecond

// mergeKeyOf — ключ склейки undo ("" — команда всегда отдельный шаг).
func mergeKeyOf(name string, args map[string]any) string {
	if name != "subtitle.setWord" || boolArg(args, "reset") {
		return ""
	}
	idx, _ := numArg(args, "index")
	return fmt.Sprintf("word:%s:%d", strArg(args, "clipId"), idx)
}

// NewService создаёт сервис с корнем проектов.
func NewService(root string, logger *slog.Logger) *Service {
	return &Service{root: root, open: map[string]*Open{}, log: logx.With(logger, logx.SubProjects)}
}

// ListItem — строка списка проектов.
type ListItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Dir       string `json:"dir"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	UpdatedAt string `json:"updatedAt"`
}

func genID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Create создаёт проект в корне.
func (s *Service) Create(name string, width, height, fps int) (*Open, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(name) == "" {
		return nil, &CommandError{Message: "Нужно название проекта.", Action: "Введите название."}
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return nil, err
	}
	id := genID()
	dir := filepath.Join(s.root, id+".vidgenproj")
	doc := NewDocument(id, name, width, height, fps)
	now := time.Now().UTC().Format(time.RFC3339)
	meta := &Meta{Name: name, CreatedAt: now, UpdatedAt: now}
	if err := Save(dir, doc, meta); err != nil {
		return nil, err
	}
	o := &Open{ID: id, Dir: dir, Doc: doc, Meta: meta, Undo: &UndoStack{}}
	s.open[id] = o
	s.log.Info("проект создан", "id", id, "name", name)
	return o.view(), nil
}

// validID — имя пакета без пути. id приходит из URL и параметров задач:
// разделители и «..» увели бы чтение и удаление за корень проектов (§17).
func validID(id string) bool {
	return id != "" && id != "." && id != ".." &&
		!strings.ContainsAny(id, "/\\\x00") && filepath.Base(id) == id
}

// view — копия для чтения снаружи. Живой документ правят команды под
// мьютексом сервиса; отдать его наружу — значит читать и сериализовать
// его без блокировки одновременно с правкой (гонка, рваный JSON).
func (o *Open) view() *Open {
	cp := *o
	cp.Doc = cloneDoc(o.Doc)
	return &cp
}

func cloneDoc(doc *Document) *Document {
	b, err := snapshot(doc)
	if err != nil {
		return doc
	}
	d, err := restore(b)
	if err != nil {
		return doc
	}
	return d
}

// List сканирует корень проектов.
func (s *Service) List() ([]ListItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []ListItem
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), ".vidgenproj") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".vidgenproj")
		if o, ok := s.open[id]; ok {
			out = append(out, ListItem{ID: id, Name: o.Doc.Project.Name, Dir: o.Dir,
				Width: o.Doc.Project.Width, Height: o.Doc.Project.Height, UpdatedAt: o.Meta.UpdatedAt})
			continue
		}
		doc, meta, err := Load(filepath.Join(s.root, e.Name()))
		if err != nil {
			s.log.Warn("пропустить битый проект", "dir", e.Name(), "err", err)
			continue
		}
		out = append(out, ListItem{ID: id, Name: doc.Project.Name, Dir: filepath.Join(s.root, e.Name()),
			Width: doc.Project.Width, Height: doc.Project.Height, UpdatedAt: meta.UpdatedAt})
	}
	return out, nil
}

// Open открывает проект по id — имени пакета в корне проектов.
func (s *Service) Open(id string) (*Open, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.openLocked(id)
	if err != nil {
		return nil, err
	}
	return o.view(), nil
}

func (s *Service) openLocked(id string) (*Open, error) {
	if o, ok := s.open[id]; ok {
		return o, nil
	}
	if !validID(id) {
		return nil, &CommandError{Message: "Проект не найден.", Action: "Обновите список проектов."}
	}
	dir := filepath.Join(s.root, id+".vidgenproj")
	doc, meta, err := Load(dir)
	if err != nil {
		return nil, &CommandError{Message: fmt.Sprintf("Не открыть проект: %s.", describeLoadErr(err)),
			Action: "Проверьте папку проекта.", Details: err.Error()}
	}
	// Ключ — имя папки, тот же id, что отдаёт List. У скопированного или
	// переименованного пакета внутри записан чужой Project.ID: с ним копия
	// открывалась бы под id оригинала и правки уходили бы не в ту папку.
	doc.Project.ID = id
	o := &Open{ID: id, Dir: dir, Doc: doc, Meta: meta, Undo: &UndoStack{}}
	s.open[id] = o
	return o, nil
}

// Get возвращает открытый проект.
func (s *Service) Get(id string) (*Open, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.open[id]
	if !ok {
		return nil, &CommandError{Message: "Проект не открыт.",
			Action: "Откройте проект из списка."}
	}
	return o.view(), nil
}

// Close сохраняет и выгружает проект.
func (s *Service) Close(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.open[id]
	if !ok {
		return nil
	}
	if err := s.saveLocked(o); err != nil {
		return err
	}
	delete(s.open, id)
	return nil
}

// Delete удаляет проект с диска (открытый — сначала закрывает).
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.open[id]; ok {
		delete(s.open, id)
		if err := os.RemoveAll(o.Dir); err != nil {
			return err
		}
		s.log.Info("проект удалён", "id", id)
		return nil
	}
	if !validID(id) {
		return &CommandError{Message: "Проект не найден.", Action: "Обновите список проектов."}
	}
	dir := filepath.Join(s.root, id+".vidgenproj")
	if _, err := os.Stat(dir); err != nil {
		return &CommandError{Message: "Проект не найден.", Action: "Обновите список проектов."}
	}
	return os.RemoveAll(dir)
}

// ApplyCommand применяет команду как одну undo-единицу и сразу сохраняет.
func (s *Service) ApplyCommand(id, name string, args map[string]any) (*Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.openLocked(id)
	if err != nil {
		return nil, err
	}
	cmd, ok := commands[name]
	if !ok {
		return nil, &CommandError{Message: fmt.Sprintf("Неизвестная команда: %s.", name),
			Action: "Обновите фронт — он новее или старее сервера."}
	}
	before, _ := json.Marshal(o.Doc)
	redo := o.Undo.future
	// Продолжение того же жеста — без новой записи отмены: откат вернёт к
	// состоянию до всей серии.
	key := mergeKeyOf(name, args)
	merged := key != "" && key == o.mergeKey && time.Since(o.mergeAt) < mergeWindow && o.Undo.CanUndo()
	o.mergeKey = ""
	if merged {
		o.Undo.future = nil
	} else if err := o.Undo.Do(o.Doc); err != nil {
		return nil, err
	}
	discard := func() {
		if !merged {
			o.Undo.DiscardLast()
		}
		o.Undo.future = redo
	}
	if err := cmd(s, o.Doc, args); err != nil {
		// Команда не применилась — снять запись отмены и вернуть документ:
		// составная команда могла упасть на полпути (импорт на 3-й реплике).
		// Redo тоже возвращаем: отказ ничего не изменил и стирать его не за что.
		discard()
		if d, rerr := restore(before); rerr == nil {
			o.Doc = d
		}
		if ce, ok := err.(*CommandError); ok {
			return nil, ce
		}
		return nil, &CommandError{Message: fmt.Sprintf("Команда не применилась: %s.", err),
			Action: "Попробуйте другие параметры."}
	}
	changed := true
	if after, _ := json.Marshal(o.Doc); string(after) == string(before) {
		// Пустая команда — не засорять undo и не стирать redo.
		discard()
		changed = false
	}
	// Серию продолжает только команда со своей записью отмены: после пустой
	// (запись снята) следующая правка приклеилась бы к чужой записи.
	if changed || merged {
		o.mergeKey, o.mergeAt = key, time.Now()
	}
	if err := s.saveLocked(o); err != nil {
		return nil, err
	}
	return cloneDoc(o.Doc), nil
}

// BatchCmd — команда в пакете.
type BatchCmd struct {
	Name string
	Args map[string]any
}

// ApplyBatch применяет несколько команд как одну undo-единицу.
func (s *Service) ApplyBatch(id string, cmds []BatchCmd) (*Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.openLocked(id)
	if err != nil {
		return nil, err
	}
	o.mergeKey = ""
	before, _ := json.Marshal(o.Doc)
	redo := o.Undo.future
	if err := o.Undo.Do(o.Doc); err != nil {
		return nil, err
	}
	// rollback возвращает документ и стеки к состоянию до пакета.
	rollback := func() {
		var doc Document
		if jerr := json.Unmarshal(before, &doc); jerr == nil {
			o.Doc = &doc
		}
		o.Undo.DiscardLast()
		o.Undo.future = redo
	}
	for i, bc := range cmds {
		cmd, ok := commands[bc.Name]
		if !ok {
			rollback()
			return nil, &CommandError{Message: fmt.Sprintf("Команда %d: неизвестная %s.", i+1, bc.Name),
				Action: "Проверьте пакет команд."}
		}
		args := bc.Args
		if args == nil {
			args = map[string]any{}
		}
		if err := cmd(s, o.Doc, args); err != nil {
			rollback() // пакет — целиком или никак
			if ce, ok := err.(*CommandError); ok {
				return nil, &CommandError{Message: fmt.Sprintf("Команда %d: %s", i+1, ce.Message),
					Action: ce.Action, Details: ce.Details}
			}
			return nil, fmt.Errorf("команда %d: %w", i+1, err)
		}
	}
	if after, _ := json.Marshal(o.Doc); string(after) == string(before) {
		o.Undo.DiscardLast()
		o.Undo.future = redo
	}
	if err := s.saveLocked(o); err != nil {
		return nil, err
	}
	return cloneDoc(o.Doc), nil
}

// Undo откатывает единицу и сохраняет.
func (s *Service) Undo(id string) (*Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.openLocked(id)
	if err != nil {
		return nil, err
	}
	if !o.Undo.CanUndo() {
		return nil, &CommandError{Message: "Нечего отменять."}
	}
	doc, err := o.Undo.Undo(o.Doc)
	if err != nil {
		return nil, err
	}
	o.Doc = doc
	o.mergeKey = "" // серия правок слова закончилась
	if err := s.saveLocked(o); err != nil {
		return nil, err
	}
	return cloneDoc(doc), nil
}

// Redo возвращает единицу и сохраняет.
func (s *Service) Redo(id string) (*Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.openLocked(id)
	if err != nil {
		return nil, err
	}
	if !o.Undo.CanRedo() {
		return nil, &CommandError{Message: "Нечего возвращать."}
	}
	doc, err := o.Undo.Redo(o.Doc)
	if err != nil {
		return nil, err
	}
	o.Doc = doc
	o.mergeKey = "" // серия правок слова закончилась
	if err := s.saveLocked(o); err != nil {
		return nil, err
	}
	return cloneDoc(doc), nil
}

func (s *Service) saveLocked(o *Open) error {
	o.Meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	o.Meta.Name = o.Doc.Project.Name
	return Save(o.Dir, o.Doc, o.Meta)
}

func describeLoadErr(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "no such file"):
		return "папка не найдена"
	case strings.Contains(msg, "неподдерживаемая версия"):
		return "формат новее этой версии программы"
	default:
		return "файл повреждён или не похож на проект"
	}
}
