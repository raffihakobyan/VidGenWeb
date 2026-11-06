package projects

import (
	"encoding/json"
	"errors"
)

// UndoCap — глубина стека отмены.
const UndoCap = 100

// UndoStack — стек снапшотов документа на бэкенде (§3).
// Одна команда фронта — одна запись отмены.
type UndoStack struct {
	past   [][]byte
	future [][]byte
}

// snapshot сериализует документ.
func snapshot(doc *Document) ([]byte, error) {
	return json.Marshal(doc)
}

// restore десериализует снимок.
func restore(b []byte) (*Document, error) {
	var d Document
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// Do фиксирует состояние ДО команды (вызывать перед применением команды).
func (u *UndoStack) Do(doc *Document) error {
	b, err := snapshot(doc)
	if err != nil {
		return err
	}
	u.past = append(u.past, b)
	if len(u.past) > UndoCap {
		u.past = u.past[len(u.past)-UndoCap:]
	}
	u.future = nil // новая команда стирает redo
	return nil
}

// DiscardLast снимает последнюю запись отмены (команда не применилась).
func (u *UndoStack) DiscardLast() {
	if len(u.past) > 0 {
		u.past = u.past[:len(u.past)-1]
	}
}

// Undo откатывает одну единицу. Возвращает документ «до».
func (u *UndoStack) Undo(current *Document) (*Document, error) {
	if len(u.past) == 0 {
		return nil, errors.New("нечего отменять")
	}
	cur, err := snapshot(current)
	if err != nil {
		return nil, err
	}
	u.future = append(u.future, cur)
	prev := u.past[len(u.past)-1]
	u.past = u.past[:len(u.past)-1]
	return restore(prev)
}

// Redo возвращает одну единицу.
func (u *UndoStack) Redo(current *Document) (*Document, error) {
	if len(u.future) == 0 {
		return nil, errors.New("нечего возвращать")
	}
	cur, err := snapshot(current)
	if err != nil {
		return nil, err
	}
	u.past = append(u.past, cur)
	next := u.future[len(u.future)-1]
	u.future = u.future[:len(u.future)-1]
	return restore(next)
}

// CanUndo / CanRedo — состояние для доступности команд (§4.4).
func (u *UndoStack) CanUndo() bool { return len(u.past) > 0 }
func (u *UndoStack) CanRedo() bool { return len(u.future) > 0 }
