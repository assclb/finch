package storage

import (
	"strings"

	"finch/internal/im"
)

// Window bounds the active timeline, including the original messages required
// to display inline replies. IDs are scoped to the current chat.
type Window struct {
	Messages     []im.Message
	Parents      map[string]im.Message
	Older, Newer bool
}

const pageSize = 50

func (s *Store) Window(t Timeline, center string) (Window, error) {
	var edge *Cursor
	if center != "" {
		edge = &Cursor{}
		if err := s.db.QueryRow("SELECT created,seq FROM messages WHERE chat=? AND id=?", t.ChatID, center).Scan(&edge.Created, &edge.Seq); err != nil {
			return Window{}, err
		}
	}
	rows, before, err := s.scan(t, edge, pageSize, false)
	if err != nil {
		return Window{}, err
	}
	var after *Cursor
	if edge != nil {
		next, more, err := s.scan(t, edge, pageSize, true)
		if err != nil {
			return Window{}, err
		}
		rows = append(rows, next...)
		after = more
	}
	parents, err := s.parents(t.ChatID, rows)
	if err != nil {
		return Window{}, err
	}
	return Window{Messages: rows, Parents: parents, Older: before != nil, Newer: after != nil}, nil
}

func (s *Store) parents(chat string, messages []im.Message) (map[string]im.Message, error) {
	args := []any{chat}
	for _, m := range messages {
		if m.Parent != "" {
			args = append(args, m.Parent)
		}
	}
	if len(args) == 1 {
		return nil, nil
	}
	q := "SELECT body FROM messages WHERE chat=? AND id IN (?" + strings.Repeat(",?", len(args)-2) + ")"
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]im.Message)
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var m im.Message
		if err = readMessage(raw, &m); err != nil {
			return nil, err
		}
		out[m.ID] = m
	}
	return out, rows.Err()
}
