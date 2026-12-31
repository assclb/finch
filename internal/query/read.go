// Package query reads the desktop's current in-memory snapshot and local
// cache. It has no transport client and cannot start a remote sync.
package query

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"finch/internal/localapi"
	"finch/internal/im"
	"finch/internal/im/storage"
)

type Chat struct {
	ID     string `json:"chat_id"`
	Name   string `json:"name"`
	Kind   int    `json:"chat_type"`
	Unread int    `json:"unread"`
	Pinned bool   `json:"pinned"`
	Muted  bool   `json:"muted"`
	Loaded bool   `json:"history_loaded"`
	Last   int64  `json:"last_time,omitempty"`
}
type Context struct {
	Active       *Chat          `json:"chat"`
	Panel        string         `json:"panel,omitempty"`
	Topic        string         `json:"topic_root_id,omitempty"`
	TopicLoading bool           `json:"topic_loading,omitempty"`
	TopicFailed  bool           `json:"topic_load_failed,omitempty"`
	Selected     []string       `json:"selected_message_ids,omitempty"`
	Focused      string         `json:"focused_message_id,omitempty"`
	Reply        string         `json:"reply_to,omitempty"`
	Draft        bool           `json:"has_draft"`
	TopicDraft   bool           `json:"has_topic_draft,omitempty"`
	Delivery     map[string]int `json:"text_outbox,omitempty"`
}
type Person struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	ChatID string `json:"chat_id,omitempty"`
	Self   bool   `json:"self,omitempty"`
}

type Snapshot struct {
	Store       *storage.Store
	Mode        string
	Current     Context
	Status      map[string]any
	Chats       []Chat
	People      []Person
	Names       map[string]string
	Senders     map[string]string
	ReceiptChat string
	Receipts    map[string][2]int
}

func (s Snapshot) Run(q localapi.Request) localapi.Reply {
	r := s.run(q)
	r.Mode = s.Mode
	return r
}

func (s Snapshot) run(q localapi.Request) localapi.Reply {
	r := localapi.Reply{OK: true, Scope: "desktop"}
	switch q.Command {
	case "status":
		r.Data = s.Status
		return r
	case "context":
		r.Data = s.Current
		return r
	case "chats":
		start, _ := strconv.Atoi(q.Cursor)
		rows := make([]Chat, 0, q.Limit)
		for i, c := range s.Chats {
			if i < start || q.Unread && c.Unread == 0 {
				continue
			}
			if len(rows) == q.Limit {
				r.Next = strconv.Itoa(i)
				break
			}
			rows = append(rows, c)
		}
		r.Data = rows
		return r
	case "people":
		return s.queryPeople(q)
	case "snapshot":
		return s.querySnapshot(q)
	}
	r.Scope = "local_cache"
	var before *storage.Cursor
	if ts, seq, ok := q.PageEdge(); ok {
		before = &storage.Cursor{Created: ts, Seq: seq}
	}
	if q.Command == "search" {
		result, err := s.Store.Search(q.Term, 0, before, q.Limit)
		if err != nil {
			return readError(err)
		}
		hits := make([]map[string]any, 0, len(result.Hits))
		for _, v := range result.Hits {
			if _, ok := s.Names[v.ChatID]; !ok && s.Mode == "live" {
				continue
			}
			hits = append(hits, map[string]any{"chat_id": v.ChatID, "chat_name": s.Names[v.ChatID], "message_id": v.ID, "sender": v.Sender, "preview": v.Preview, "created": v.Created, "type": v.Kind})
		}
		r.Data, r.Next = hits, cursor(result.Older)
		return r
	}
	return s.timeline(q, before)
}

func (s Snapshot) timeline(q localapi.Request, before *storage.Cursor) localapi.Reply {
	r := localapi.Reply{OK: true, Scope: "local_cache"}
	chat := q.Chat
	if chat == "" && s.Current.Active != nil {
		chat = s.Current.Active.ID
	}
	if chat == "" {
		return localapi.Fail("no_chat", "请打开会话或指定 --chat")
	}
	var target *Chat
	for i := range s.Chats {
		if s.Chats[i].ID == chat {
			target = &s.Chats[i]
			break
		}
	}
	if target == nil {
		return localapi.Fail("unknown_chat", "该会话不在已加载的列表中")
	}
	if q.Command == "inspect" {
		m, err := s.Store.Get(chat, q.ID)
		if err != nil {
			return readError(err)
		}
		r.Data = s.describe(m)
		return r
	}
	data := map[string]any{"chat": target}
	timeline := storage.Timeline{ChatID: chat, ExcludeTopicOnly: s.Mode == "live"}
	if q.Command == "thread" {
		id := q.ID
		if id == "" && s.Current.Active != nil && chat == s.Current.Active.ID {
			id = s.Current.Topic
		}
		if id == "" || id == "0" {
			return localapi.Fail("no_thread", "请打开话题或指定根消息 ID")
		}
		root, err := s.Store.Get(chat, id)
		if err != nil {
			return readError(err)
		}
		if root.IsTopicReply() {
			root, err = s.Store.Get(chat, root.Root)
			if err != nil {
				return readError(err)
			}
		}
		if root.Scope != "topic" && root.ThreadReplies == 0 {
			counts, err := s.Store.ReplyCounts(chat, []im.Message{root})
			if err != nil {
				return readError(err)
			}
			if counts[root.ID] == 0 {
				return localapi.Fail("not_thread", "本地未找到这条消息对应的话题")
			}
		}
		timeline.Root = root.ID
		data["root"] = s.describe(root)
	} else if q.Command != "messages" {
		return localapi.Fail("invalid_request", "未知命令")
	}
	page, err := s.Store.Page(timeline, before, q.Limit)
	if err != nil {
		return readError(err)
	}
	if !target.Loaded && before == nil && len(page.Messages) == 0 && q.Command == "messages" {
		return localapi.Fail("not_cached", "该会话尚无本地历史，请先在飞简打开会话")
	}
	rows := make([]map[string]any, 0, len(page.Messages))
	for _, m := range page.Messages {
		rows = append(rows, s.describe(m))
	}
	data["messages"] = rows
	r.Data, r.Next = data, cursor(page.Older)
	return r
}

func cursor(c *storage.Cursor) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", c.Created, c.Seq)
}

func readError(err error) localapi.Reply {
	if errors.Is(err, sql.ErrNoRows) {
		return localapi.Fail("not_cached", "当前会话的本地缓存没有这条消息")
	}
	return localapi.Fail("cache_error", "本地缓存读取失败")
}

func (s Snapshot) describe(m im.Message) map[string]any {
	sender := m.SenderName
	if name := s.Senders[m.From]; name != "" {
		sender = name
	}
	if m.Direction == "out" {
		sender = "我"
	}
	row := map[string]any{"message_id": m.ID, "chat_id": m.ChatID, "sender": sender, "sender_id": m.From, "direction": m.Direction, "type": m.Type, "created": m.Created}
	if m.Removed {
		row["removed"] = true
		return row
	}
	row["text"] = m.Content
	if counts, ok := s.Receipts[m.ID]; ok && s.ReceiptChat == m.ChatID && m.Direction == "out" {
		row["read_count"], row["unread_count"] = counts[0], counts[1]
	}
	if m.Parent != "" && m.Parent != "0" {
		row["parent_id"] = m.Parent
	}
	if m.IsTopicReply() {
		row["root_id"] = m.Root
	}
	if m.ThreadReplies > 0 {
		row["reply_count"] = m.ThreadReplies
	}
	if m.Scope == "topic" {
		row["topic"] = true
	}
	if m.Mentioned {
		row["at_me"] = true
	}
	if m.Updated > 0 {
		row["updated"] = m.Updated
	}
	var files []map[string]any
	add := func(f *im.Attachment) {
		if f != nil {
			files = append(files, map[string]any{"name": f.Name, "size": f.Size, "image": f.Image})
		}
	}
	add(m.Attachment)
	for _, f := range m.Fragments {
		add(f.Photo)
	}
	if len(files) > 0 {
		row["attachments"] = files
	}
	if links := ExtractDocLinks(m); len(links) > 0 {
		row["doc_links"] = links
	}
	if links := im.ExtractLinks(m); len(links) > 0 {
		row["links"] = links
	}
	return row
}

func (s Snapshot) queryPeople(q localapi.Request) localapi.Reply {
	byID := make(map[string]Person, len(s.People))
	order := make([]string, 0, len(s.People))
	upsert := func(p Person) {
		p.UserID = strings.TrimSpace(p.UserID)
		p.Name = strings.TrimSpace(p.Name)
		if p.UserID == "" || p.UserID == "0" {
			return
		}
		if cur, ok := byID[p.UserID]; ok {
			if cur.Name == "" || cur.Name == cur.UserID {
				cur.Name = p.Name
			}
			if cur.ChatID == "" {
				cur.ChatID = p.ChatID
			}
			cur.Self = cur.Self || p.Self
			byID[p.UserID] = cur
			return
		}
		if p.Name == "" {
			return
		}
		byID[p.UserID] = p
		order = append(order, p.UserID)
	}
	for _, p := range s.People {
		upsert(p)
	}
	if s.Store != nil {
		if hints, err := s.Store.KnownSenders(500); err == nil {
			for _, h := range hints {
				upsert(Person{UserID: h.UserID, Name: h.Name})
			}
		}
	}
	term := strings.ToLower(strings.TrimSpace(q.Term))
	matched := make([]Person, 0, len(order))
	for _, id := range order {
		p := byID[id]
		if term != "" && !strings.Contains(strings.ToLower(p.Name), term) && !strings.Contains(strings.ToLower(p.UserID), term) {
			continue
		}
		matched = append(matched, p)
	}
	rank := func(p Person) int {
		if term == "" {
			if p.Self {
				return 0
			}
			if p.ChatID != "" {
				return 1
			}
			return 2
		}
		lower := strings.ToLower(p.Name)
		switch {
		case lower == term || strings.ToLower(p.UserID) == term:
			return 0
		case strings.HasPrefix(lower, term):
			return 1
		case p.ChatID != "":
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		ri, rj := rank(matched[i]), rank(matched[j])
		if ri != rj {
			return ri < rj
		}
		if matched[i].Name != matched[j].Name {
			return matched[i].Name < matched[j].Name
		}
		return matched[i].UserID < matched[j].UserID
	})
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	start, _ := strconv.Atoi(q.Cursor)
	if start > len(matched) {
		start = len(matched)
	}
	end := start + limit
	next := ""
	if end < len(matched) {
		next = strconv.Itoa(end)
	} else {
		end = len(matched)
	}
	return localapi.Reply{OK: true, Scope: "local_cache", Data: matched[start:end], Next: next}
}

func (s Snapshot) querySnapshot(q localapi.Request) localapi.Reply {
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	data := map[string]any{"context": s.Current}
	if s.Current.Active == nil {
		return localapi.Reply{OK: true, Scope: "desktop", Data: data}
	}
	active := s.Current.Active
	allLinks := make([]DocLink, 0)
	seenLinks := map[string]bool{}
	collectLinks := func(row map[string]any) {
		links, ok := row["doc_links"].([]DocLink)
		if !ok {
			return
		}
		for _, l := range links {
			if !seenLinks[l.URL] {
				seenLinks[l.URL] = true
				allLinks = append(allLinks, l)
			}
		}
	}
	timeline := storage.Timeline{ChatID: active.ID, ExcludeTopicOnly: s.Mode == "live"}
	if page, err := s.Store.Page(timeline, nil, limit); err == nil {
		if !active.Loaded && len(page.Messages) == 0 {
			data["messages"] = []map[string]any{}
			data["messages_status"] = "not_cached"
		} else {
			rows := make([]map[string]any, 0, len(page.Messages))
			for _, m := range page.Messages {
				row := s.describe(m)
				collectLinks(row)
				rows = append(rows, row)
			}
			data["messages"] = rows
			if next := cursor(page.Older); next != "" {
				data["messages_next_cursor"] = next
			}
		}
	} else {
		data["messages_status"] = "cache_error"
	}
	if topicID := s.Current.Topic; topicID != "" && topicID != "0" {
		root, err := s.Store.Get(active.ID, topicID)
		if err == nil && root.IsTopicReply() {
			root, err = s.Store.Get(active.ID, root.Root)
		}
		if err != nil {
			data["thread_status"] = "not_cached"
		} else {
			tpage, terr := s.Store.Page(storage.Timeline{ChatID: active.ID, Root: root.ID, ExcludeTopicOnly: s.Mode == "live"}, nil, limit)
			if terr != nil {
				data["thread_status"] = "cache_error"
			} else {
				rootRow := s.describe(root)
				collectLinks(rootRow)
				replies := make([]map[string]any, 0, len(tpage.Messages))
				for _, m := range tpage.Messages {
					row := s.describe(m)
					collectLinks(row)
					replies = append(replies, row)
				}
				threadData := map[string]any{"root": rootRow, "messages": replies}
				if next := cursor(tpage.Older); next != "" {
					threadData["next_cursor"] = next
				}
				data["thread"] = threadData
			}
		}
	}
	if len(allLinks) > 0 {
		data["doc_links"] = allLinks
	}
	return localapi.Reply{OK: true, Scope: "local_cache", Data: data}
}
