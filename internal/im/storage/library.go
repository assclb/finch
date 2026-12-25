package storage

import (
	"database/sql"
	"errors"
	"finch/internal/im"
)

func (s *Store) Get(chat, id string) (im.Message, error) {
	var data []byte
	var m im.Message
	if err := s.db.QueryRow("SELECT body FROM messages WHERE chat=? AND id=?", chat, id).Scan(&data); err != nil {
		return m, err
	}
	err := readMessage(data, &m)
	return m, err
}

func (s *Store) HasAttachment(key string) bool {
	var n int
	err := s.db.QueryRow(`SELECT 1 FROM messages
 WHERE coalesce(json_extract(body,'$.removed'),0)=0
 AND (json_extract(body,'$.attachment.key')=? OR
 EXISTS (SELECT 1 FROM json_each(body,'$.fragments') WHERE json_extract(value,'$.photo.key')=?))
 LIMIT 1`, key, key).Scan(&n)
	return !errors.Is(err, sql.ErrNoRows)
}

func (s *Store) Attachments(chat string) ([]im.Message, error) {
	rows, err := s.db.Query(`SELECT body FROM messages
 WHERE chat=? AND coalesce(json_extract(body,'$.removed'),0)=0
 AND (json_extract(body,'$.attachment.key') IS NOT NULL OR
 EXISTS (SELECT 1 FROM json_each(body,'$.fragments') WHERE json_extract(value,'$.photo.key') IS NOT NULL))
 ORDER BY created DESC,seq DESC LIMIT 100`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []im.Message
	for rows.Next() {
		var data []byte
		var m im.Message
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := readMessage(data, &m); err != nil {
			return nil, err
		}
		// Keep the original message ID and content for navigation and search.
		runs := m.Fragments
		m.Fragments = nil
		if m.Attachment != nil && m.Attachment.Key != "" {
			out = append(out, m)
		}
		for _, run := range runs {
			if len(out) >= 100 {
				break
			}
			if run.Photo != nil && run.Photo.Key != "" {
				m.Attachment = run.Photo
				out = append(out, m)
			}
		}
		if len(out) >= 100 {
			break
		}
	}
	return out, rows.Err()
}

func (s *Store) SaveDesktop(data []byte) error {
	_, err := s.db.Exec("INSERT OR REPLACE INTO desktop_state(id,body) VALUES(1,?)", data)
	return err
}
func (s *Store) Desktop() ([]byte, error) {
	var data []byte
	err := s.db.QueryRow("SELECT body FROM desktop_state WHERE id=1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

func (s *Store) UnreadAnchor(chat string, count int) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM messages WHERE chat=?
 AND (position>0 OR json_extract(body,'$.thread_only') IS NULL)
 ORDER BY created DESC,seq DESC LIMIT 1 OFFSET ?`, chat, max(0, count-1)).Scan(&id)
	return id, err
}

func (s *Store) Sequence(chat, id string) int64 {
	var seq int64
	if s.db.QueryRow("SELECT seq FROM messages WHERE chat=? AND id=?", chat, id).Scan(&seq) != nil {
		return 0
	}
	return seq
}
