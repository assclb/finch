// Package storage stores one account's offline timeline in SQLite.
package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sync/atomic"

	"finch/internal/im"
	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	db       *sql.DB
	revision atomic.Uint64
}

// Normalize legacy display text on read, without rewriting the user's cache.
func readMessage(raw []byte, m *im.Message) error {
	if err := json.Unmarshal(raw, m); err != nil {
		return err
	}
	m.Content, m.Fragments = im.DisplayContent(m.Type, m.Content, m.Fragments, "")
	return nil
}

// Revision changes after committed message writes, including recalls and evictions.
func (s *Store) Revision() uint64 { return s.revision.Load() }

const schema = `
CREATE TABLE IF NOT EXISTS desktop_state(id INTEGER PRIMARY KEY,body BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS messages (
 seq INTEGER PRIMARY KEY,
 chat TEXT NOT NULL,
 id TEXT NOT NULL,
 anchor TEXT NOT NULL,
 created INTEGER NOT NULL,
 position INTEGER NOT NULL,
 body TEXT NOT NULL,
 UNIQUE(chat,id)
);
CREATE INDEX IF NOT EXISTS timeline ON messages(chat,created,seq);
CREATE INDEX IF NOT EXISTS topics ON messages(chat,anchor,created,seq);
CREATE INDEX IF NOT EXISTS topic_replies ON messages(chat,json_extract(body,'$.root_id'),created,seq)
 WHERE json_extract(body,'$.root_id') IS NOT NULL;
CREATE INDEX IF NOT EXISTS positions ON messages(chat,position);
CREATE TABLE IF NOT EXISTS chats (
 id TEXT PRIMARY KEY,
 name TEXT NOT NULL,
 kind INTEGER NOT NULL
);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	if err = migrateQuotes(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Only a positioned echo may replace an unpositioned local record.
// Keep its original outgoing direction if the echo arrived on the inbound stream.
const upsert = `
INSERT INTO messages(chat,id,anchor,created,position,body)
VALUES (?,?,?,?,?,?)
ON CONFLICT(chat,id) DO UPDATE SET
 anchor=excluded.anchor, created=excluded.created, position=excluded.position,
 body=CASE WHEN json_extract(messages.body,'$.direction')='out'
  THEN json_set(excluded.body,'$.direction','out') ELSE excluded.body END
WHERE messages.position=0 AND excluded.position>0
 AND coalesce(json_extract(messages.body,'$.removed'),0)=0
`

// Save writes a batch atomically. The count includes inserts and echo completions.
func (s *Store) Save(batch []im.Message) (int, error) {
	return s.save(batch, upsert)
}

// Sync applies authoritative history, including edits and recalls.
func (s *Store) Sync(batch []im.Message) (int, error) {
	return s.save(batch, `INSERT INTO messages(chat,id,anchor,created,position,body)
 VALUES (?,?,?,?,?,?) ON CONFLICT(chat,id) DO UPDATE SET
 anchor=excluded.anchor, created=excluded.created, position=excluded.position, body=excluded.body
 WHERE messages.body<>excluded.body
 AND coalesce(json_extract(messages.body,'$.removed'),0)=0
 AND (json_extract(excluded.body,'$.removed')=1 OR
 coalesce(json_extract(excluded.body,'$.updated'),0)>=coalesce(json_extract(messages.body,'$.updated'),0))`)
}

func (s *Store) save(batch []im.Message, query string) (int, error) {
	if len(batch) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(query)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	touch, err := tx.Prepare(`
INSERT INTO chats(id,name,kind) VALUES (?,?,?)
ON CONFLICT(id) DO UPDATE SET
 name=CASE WHEN chats.name='' THEN excluded.name ELSE chats.name END,
 kind=CASE WHEN chats.kind=0 THEN excluded.kind ELSE chats.kind END
WHERE (chats.name='' AND excluded.name<>'') OR (chats.kind=0 AND excluded.kind<>0)`)
	if err != nil {
		return 0, err
	}
	defer touch.Close()
	changed := 0
	for i, m := range batch {
		if err = m.Validate(); err != nil {
			return 0, fmt.Errorf("record %d: %w", i+1, err)
		}
		if m.Removed {
			m = m.AsRemoved()
		}
		body, err := json.Marshal(m)
		if err != nil {
			return 0, err
		}
		r, err := stmt.Exec(m.ChatID, m.ID, m.Anchor, m.Created, m.Position, string(body))
		if err != nil {
			return 0, err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return 0, err
		}
		if n > 0 {
			if _, err = touch.Exec(m.ChatID, m.ChatName, m.ChatType); err != nil {
				return 0, err
			}
			changed++
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	if changed > 0 {
		s.revision.Add(1)
	}
	return changed, nil
}

// Positions excludes local placeholders. A missing chat returns (0,0,nil).
func (s *Store) Positions(chat string) (first, last int64, err error) {
	err = s.db.QueryRow(`SELECT coalesce(min(position),0),coalesce(max(position),0)
 FROM messages WHERE chat=? AND position>0`, chat).Scan(&first, &last)
	return
}

// ForgetHistory releases an inactive conversation in the in-memory desktop cache.
func (s *Store) ForgetHistory(chat string) error {
	_, err := s.db.Exec("DELETE FROM messages WHERE chat=?", chat)
	if err == nil {
		s.revision.Add(1)
	}
	return err
}
