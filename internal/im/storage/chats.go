package storage

import (
	"errors"

	"finch/internal/im"
)

type ChatSummary struct {
	ID   string
	Name string
	Type int
	Last im.Message
}

// Chats looks up the newest row per chat via the timeline index. It never
// treats the most recently imported historical record as the newest message.
func (s *Store) Chats(limit int) ([]ChatSummary, error) {
	if limit < 1 || limit > 500 {
		return nil, errors.New("expected 1..500 chats")
	}
	rows, err := s.db.Query(`
 SELECT c.id,c.name,c.kind,m.body FROM chats c
 JOIN messages m ON m.seq=(
  SELECT seq FROM messages WHERE chat=c.id AND coalesce(json_extract(body,'$.thread_only'),0)=0
  ORDER BY created DESC,seq DESC LIMIT 1
 )
 ORDER BY m.created DESC,m.seq DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var chats []ChatSummary
	for rows.Next() {
		var c ChatSummary
		var body []byte
		if err = rows.Scan(&c.ID, &c.Name, &c.Type, &body); err != nil {
			return nil, err
		}
		if err = readMessage(body, &c.Last); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

// RecentPeer is an optional hint for a newly listed direct chat whose latest
// message is outgoing. Bound the lookup and return only the sender ID.
func (s *Store) RecentPeer(chat string) string {
	var id string
	err := s.db.QueryRow(`SELECT json_extract(body,'$.from_id') AS peer
FROM (SELECT body FROM messages WHERE chat=? ORDER BY created DESC,seq DESC LIMIT 50)
WHERE json_extract(body,'$.chat_type')=? AND json_extract(body,'$.direction')='in'
 AND json_extract(body,'$.msg_type')!=? AND peer NOT IN ('','0') LIMIT 1`, chat, im.Direct, im.SystemMessage).Scan(&id)
	if err != nil {
		return ""
	}
	return id
}

type SenderHint struct {
	UserID string
	Name   string
}

// KnownSenders returns distinct cached message senders ordered by most recent
// activity, giving local people lookup coverage beyond the in-memory LRU.
func (s *Store) KnownSenders(limit int) ([]SenderHint, error) {
	if limit < 1 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := s.db.Query(`
SELECT json_extract(body,'$.from_id') AS uid,
       json_extract(body,'$.sender_name') AS name,
       MAX(created) AS last_seen
FROM messages
WHERE coalesce(json_extract(body,'$.from_id'),'') NOT IN ('','0')
  AND coalesce(json_extract(body,'$.sender_name'),'') != ''
  AND coalesce(json_extract(body,'$.msg_type'),0) != ?
GROUP BY uid
ORDER BY last_seen DESC
LIMIT ?`, im.SystemMessage, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SenderHint
	for rows.Next() {
		var uid, name string
		var last int64
		if err := rows.Scan(&uid, &name, &last); err != nil {
			return nil, err
		}
		if uid == "" || name == "" || name == uid {
			continue
		}
		out = append(out, SenderHint{UserID: uid, Name: name})
	}
	return out, rows.Err()
}
