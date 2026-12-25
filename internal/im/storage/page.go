package storage

import (
	"errors"
	"slices"
	"strings"

	"finch/internal/im"
)

// Timeline selects a chat, optionally narrowed to a topic or a literal search.
type Timeline struct {
	ChatID           string
	Anchor           *string
	Root             string
	Match            string
	ExcludeTopicOnly bool
	IncludeMessage   string
}

type Cursor struct{ Created, Seq int64 }
type Page struct {
	Messages []im.Message
	Older    *Cursor
}

func (s *Store) Page(t Timeline, before *Cursor, limit int) (Page, error) {
	messages, older, err := s.scan(t, before, limit, false)
	return Page{Messages: messages, Older: older}, err
}

// scan reads in either direction. A forward read includes its anchor, so the
// two sides of a centered window meet without a missing or duplicated row.
func (s *Store) scan(t Timeline, edge *Cursor, limit int, forward bool) ([]im.Message, *Cursor, error) {
	if limit < 1 || limit > 500 || t.ChatID == "" {
		return nil, nil, errors.New("expected a chat and page size 1..500")
	}
	query := "SELECT seq,body FROM messages WHERE chat=?"
	args := []any{t.ChatID}
	if t.ExcludeTopicOnly && t.Root == "" && t.Match == "" {
		query += " AND (position>0 OR id=? OR json_extract(body,'$.thread_only') IS NULL)"
		args = append(args, t.IncludeMessage)
	}
	if t.Anchor != nil {
		query += " AND anchor=?"
		args = append(args, *t.Anchor)
	}
	if t.Root != "" {
		query += " AND anchor<>'' AND anchor!=id AND coalesce(json_extract(body,'$.thread_id'),'')!=id AND json_extract(body,'$.root_id')=? AND id!=?"
		args = append(args, t.Root, t.Root)
	}
	if term := strings.TrimSpace(t.Match); term != "" {
		query += ` AND instr(lower(coalesce(json_extract(body,'$.sender_name'),'') || ' ' ||
   coalesce(json_extract(body,'$.content'),'')),lower(?))>0`
		args = append(args, term)
	}
	if edge != nil {
		if forward {
			query += " AND (created,seq)>=(?,?)"
		} else {
			query += " AND (created,seq)<(?,?)"
		}
		args = append(args, edge.Created, edge.Seq)
	}
	if forward {
		query += " ORDER BY created,seq LIMIT ?"
	} else {
		query += " ORDER BY created DESC,seq DESC LIMIT ?"
	}
	rows, err := s.db.Query(query, append(args, limit+1)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	messages := make([]im.Message, 0, limit)
	var last Cursor
	var more *Cursor
	for rows.Next() {
		if len(messages) == limit {
			more = &last
			break
		}
		var raw []byte
		if err = rows.Scan(&last.Seq, &raw); err != nil {
			return nil, nil, err
		}
		var m im.Message
		if err = readMessage(raw, &m); err != nil {
			return nil, nil, err
		}
		last.Created = m.Created
		messages = append(messages, m)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	if !forward {
		slices.Reverse(messages)
	}
	return messages, more, nil
}
