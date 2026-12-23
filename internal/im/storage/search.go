package storage

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"finch/internal/im"
)

// Hit contains only the fields needed by the sidebar. Message identity is
// scoped to its conversation, including for repeated IDs and same-second rows.
type Hit struct {
	ChatID, ID, Sender, Preview string
	Created                     int64
	Kind                        int
}

type SearchPage struct {
	Hits  []Hit
	Older *Cursor
}

// Search looks only in the local store. Match literals, including '%' and '_',
// and return a short excerpt around the first occurrence even in long posts.
func (s *Store) Search(term string, kind int, before *Cursor, limit int) (SearchPage, error) {
	return s.SearchFiltered(term, kind, before, limit, Filters{})
}

type Filters struct{ Chat, Sender, Date string }

func (s *Store) SearchFiltered(term string, kind int, before *Cursor, limit int, filters Filters) (SearchPage, error) {
	term = strings.TrimSpace(term)
	if term == "" || limit < 1 || limit > 100 || kind != 0 && kind != im.FileMessage && kind != im.ImageMessage {
		return SearchPage{}, errors.New("invalid search term, type or page size")
	}
	query := `WITH source AS (
 SELECT chat,id,seq,created,json_extract(body,'$.msg_type') AS kind,
 json_extract(body,'$.fragments') AS runs,
 coalesce(json_extract(body,'$.sender_name'),'') AS sender,
 coalesce(json_extract(body,'$.content'),'') AS content,
 coalesce(json_extract(body,'$.attachment.name'),'') AS filename
 FROM messages WHERE coalesce(json_extract(body,'$.removed'),0)=0`
	var args []any
	if name := strings.TrimSpace(filters.Chat); name != "" {
		query += " AND chat IN (SELECT id FROM chats WHERE instr(lower(name),lower(?))>0)"
		args = append(args, name)
	}
	if name := strings.TrimSpace(filters.Sender); name != "" {
		query += " AND instr(lower(coalesce(json_extract(body,'$.sender_name'),'')),lower(?))>0"
		args = append(args, name)
	}
	if date := strings.TrimSpace(filters.Date); date != "" {
		day, err := time.ParseInLocation("2006-01-02", date, time.Local)
		if err != nil {
			return SearchPage{}, err
		}
		query += " AND created>=? AND created<?"
		args = append(args, day.Unix(), day.AddDate(0, 0, 1).Unix())
	}
	if before != nil {
		query += " AND (created,seq)<(?,?)"
		args = append(args, before.Created, before.Seq)
	}
	query += `), snippets AS (
 SELECT *,CASE WHEN filename<>'' AND instr(content,filename)=0
 THEN content || ' ' || filename ELSE content END AS preview FROM source`
	if kind != 0 {
		query += " WHERE kind=?"
		args = append(args, kind)
	}
	query += `) SELECT chat,id,seq,created,kind,sender,preview,instr(lower(preview),lower(?)) AS pos,
 CASE WHEN kind=14 OR substr(preview,1,3)='<p>' THEN runs END
 FROM snippets WHERE pos>0 OR instr(lower(sender),lower(?))>0
 ORDER BY created DESC,seq DESC LIMIT ?`
	rows, err := s.db.Query(query, append(args, term, term, limit+1)...)
	if err != nil {
		return SearchPage{}, err
	}
	defer rows.Close()
	var out SearchPage
	var last Cursor
	for rows.Next() {
		if len(out.Hits) == limit {
			out.Older = &last
			break
		}
		var h Hit
		var pos int
		var raw []byte
		if err := rows.Scan(&h.ChatID, &h.ID, &last.Seq, &h.Created, &h.Kind, &h.Sender, &h.Preview, &pos, &raw); err != nil {
			return SearchPage{}, err
		}
		var runs []im.Fragment
		if len(raw) == 0 || json.Unmarshal(raw, &runs) == nil {
			h.Preview, _ = im.DisplayContent(h.Kind, h.Preview, runs, "")
		}
		last.Created = h.Created
		if len(h.Preview) > 80 {
			r := []rune(h.Preview)
			start := min(len(r), max(0, pos-9))
			h.Preview = string(r[start:min(len(r), start+80)])
			if start > 0 {
				h.Preview = "…" + h.Preview
			}
		}
		out.Hits = append(out.Hits, h)
	}
	return out, rows.Err()
}
