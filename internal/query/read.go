// Package query reads the desktop's current in-memory snapshot and local
// cache. It has no transport client and cannot start a remote sync.
package query

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"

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
type Snapshot struct {
	Store       *storage.Store
	Mode        string
	Current     Context
	Status      map[string]any
	Chats       []Chat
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
	return row
}
