package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"finch/internal/im"
)

// Older caches inferred topic membership from root_id alone. Only repair
// positioned group quotes with a known ordinary root in the same chat.
// New records may have explicit topic evidence absent from the old schema.
func migrateQuotes(db *sql.DB) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version >= 1 {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`UPDATE messages AS m
 SET anchor='', body=json_remove(json_set(body,'$.scope','chat'),'$.anchor')
 WHERE position>0 AND anchor<>'' AND json_extract(body,'$.chat_type')=2
 AND json_extract(body,'$.parent_id') NOT IN ('','0')
 AND json_extract(body,'$.root_id') NOT IN ('','0',m.id)
 AND coalesce(json_extract(body,'$.thread_id'),'') IN ('','0',m.id,json_extract(body,'$.root_id'))
 AND coalesce(json_extract(body,'$.thread_only'),0)=0
 AND coalesce(json_extract(body,'$.thread_replies'),0)=0
 AND EXISTS (SELECT 1 FROM messages AS root WHERE root.chat=m.chat
  AND root.id=json_extract(m.body,'$.root_id') AND root.anchor='');
 PRAGMA user_version=1;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ReplyCounts reads only roots in the current window, not every group message.
// The thread anchor supplied by a server can differ from the root message ID.
func (s *Store) ReplyCounts(chat string, window []im.Message) (map[string]int, error) {
	args := []any{chat}
	for _, m := range window {
		if m.ChatID == chat && !m.Removed && !m.IsTopicReply() {
			args = append(args, m.ID)
		}
	}
	if len(args) == 1 {
		return nil, nil
	}
	q := "SELECT json_extract(body,'$.root_id') AS root,count(*) FROM messages WHERE chat=? AND anchor<>'' AND anchor!=id AND coalesce(json_extract(body,'$.thread_id'),'')!=id AND json_extract(body,'$.root_id') IN (?" + strings.Repeat(",?", len(args)-2) + ") AND id!=root AND coalesce(json_extract(body,'$.removed'),0)=0 GROUP BY root"
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var root string
		var n int
		if err = rows.Scan(&root, &n); err != nil {
			return nil, err
		}
		counts[root] = n
	}
	return counts, rows.Err()
}

// TopicPreviews fetches up to limit latest non-removed replies per root in a
// single SQL query, avoiding N+1 queries when opening group chats with topics.
func (s *Store) TopicPreviews(chat string, roots []string, excludeID string, limit int) (map[string][]im.Message, error) {
	if len(roots) == 0 || limit <= 0 {
		return nil, nil
	}
	args := make([]any, 0, len(roots)+3)
	args = append(args, chat)
	for _, r := range roots {
		args = append(args, r)
	}
	args = append(args, excludeID, limit)
	q := `SELECT root, body FROM (
 SELECT json_extract(body,'$.root_id') AS root, body, created, seq,
  ROW_NUMBER() OVER (PARTITION BY json_extract(body,'$.root_id') ORDER BY created DESC, seq DESC) AS rn
 FROM messages
 WHERE chat=? AND anchor<>'' AND anchor!=id AND coalesce(json_extract(body,'$.thread_id'),'')!=id AND json_extract(body,'$.root_id') IN (?` + strings.Repeat(",?", len(roots)-1) + `)
  AND id != json_extract(body,'$.root_id')
  AND id != ?
  AND coalesce(json_extract(body,'$.removed'),0)=0
) WHERE rn <= ? ORDER BY root, created ASC, seq ASC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]im.Message, len(roots))
	for rows.Next() {
		var root string
		var raw []byte
		if err = rows.Scan(&root, &raw); err != nil {
			return nil, err
		}
		var m im.Message
		if json.Unmarshal(raw, &m) == nil && m.ID != "" {
			out[root] = append(out[root], m)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// TopicReplies returns one bounded page and the quoted parents needed for
// nested replies, including parents outside the current page.
func (s *Store) TopicReplies(chat, root string, before *Cursor) (Page, map[string]im.Message, error) {
	if root == "" || root == "0" {
		return Page{}, nil, errors.New("missing topic root")
	}
	page, err := s.Page(Timeline{ChatID: chat, Root: root}, before, pageSize)
	if err != nil {
		return Page{}, nil, err
	}
	parents, err := s.parents(chat, page.Messages)
	return page, parents, err
}
