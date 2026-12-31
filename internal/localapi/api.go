// Package localapi is the local IPC protocol shared by the app and its CLIs.
// It deliberately has no dependency on MyGo, SQLite or the account client.
package localapi

import (
	"fmt"
	"strconv"
	"strings"
)

type Request struct {
	Command     string `json:"command"`
	Chat        string `json:"chat,omitempty"`
	ID          string `json:"id,omitempty"`
	Term        string `json:"term,omitempty"`
	Unread      bool   `json:"unread,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Cursor      string `json:"cursor,omitempty"`
	Text        string `json:"text,omitempty"`
	ReplyTo     string `json:"reply_to,omitempty"`
	Root        string `json:"root,omitempty"`
	InThread    bool   `json:"in_thread,omitempty"`
	Emoji       string `json:"emoji,omitempty"`
	Remove      bool   `json:"remove,omitempty"`
	AtMeOnly    bool   `json:"at_me_only,omitempty"`
	IgnoreMuted bool   `json:"ignore_muted,omitempty"`
}

type Event struct {
	Type        string   `json:"type"`
	Mode        string   `json:"mode,omitempty"`
	ChatID      string   `json:"chat_id,omitempty"`
	ChatName    string   `json:"chat_name,omitempty"`
	ChatType    int      `json:"chat_type,omitempty"`
	IsDirect    bool     `json:"is_direct,omitempty"`
	IsSelfChat  bool     `json:"is_self_chat,omitempty"`
	MsgID       string   `json:"msg_id,omitempty"`
	MsgType     int      `json:"msg_type,omitempty"`
	SenderID    string   `json:"sender_id,omitempty"`
	SenderName  string   `json:"sender_name,omitempty"`
	SenderIsBot bool     `json:"sender_is_bot,omitempty"`
	Content     string   `json:"content,omitempty"`
	Links       []string `json:"links,omitempty"`
	Created     int64    `json:"created,omitempty"`
	RootID      string   `json:"root_id,omitempty"`
	ParentID    string   `json:"parent_id,omitempty"`
	ThreadID    string   `json:"thread_id,omitempty"`
	ThreadOnly  bool     `json:"thread_only,omitempty"`
	AtMe        bool     `json:"at_me,omitempty"`
	AtAll       bool     `json:"at_all,omitempty"`
	FromSelf    bool     `json:"from_self,omitempty"`
	Muted       bool     `json:"muted,omitempty"`
	GateOpen    bool     `json:"gate_open,omitempty"`
}

type Reply struct {
	OK    bool   `json:"ok"`
	Mode  string `json:"mode,omitempty"`
	Scope string `json:"scope,omitempty"`
	Data  any    `json:"data,omitempty"`
	Next  string `json:"next_cursor,omitempty"`
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

func Fail(code, message string) Reply {
	return Reply{Code: code, Error: message}
}

func (q Request) Validate() error {
	if q.Limit < 0 || q.Limit > 100 || len(q.Term) > 1024 || len(q.Chat) > 256 || len(q.ID) > 256 || len(q.ReplyTo) > 256 || len(q.Root) > 256 || len(q.Emoji) > 64 || len(q.Text) > 8192 {
		return fmt.Errorf("参数长度或分页范围超出限制")
	}
	if q.Unread && q.Command != "chats" ||
		q.Term != "" && q.Command != "search" && q.Command != "people" ||
		q.Chat != "" && q.Command != "messages" && q.Command != "thread" && q.Command != "inspect" && q.Command != "watch" && q.Command != "reply" && q.Command != "react" ||
		q.ID != "" && q.Command != "thread" && q.Command != "inspect" && q.Command != "react" ||
		(q.Text != "" || q.ReplyTo != "" || q.Root != "" || q.InThread) && q.Command != "reply" ||
		(q.Emoji != "" || q.Remove) && q.Command != "react" ||
		(q.AtMeOnly || q.IgnoreMuted) && q.Command != "watch" {
		return fmt.Errorf("参数与命令不匹配")
	}
	switch q.Command {
	case "status", "context", "inspect", "trigger_reload":
		if q.Limit != 0 || q.Cursor != "" {
			return fmt.Errorf("该命令不支持分页")
		}
		if q.Command == "inspect" && strings.TrimSpace(q.ID) == "" {
			return fmt.Errorf("请指定消息 ID")
		}
	case "watch":
		if q.Limit != 0 || q.Cursor != "" {
			return fmt.Errorf("watch 命令不支持分页")
		}
	case "reply":
		if q.Limit != 0 || q.Cursor != "" {
			return fmt.Errorf("reply 命令不支持分页")
		}
		if strings.TrimSpace(q.Chat) == "" {
			return fmt.Errorf("请指定目标会话 chat_id")
		}
		if strings.TrimSpace(q.Text) == "" {
			return fmt.Errorf("请提供回复内容")
		}
	case "react":
		if q.Limit != 0 || q.Cursor != "" {
			return fmt.Errorf("react 命令不支持分页")
		}
		if strings.TrimSpace(q.Chat) == "" || strings.TrimSpace(q.ID) == "" || strings.TrimSpace(q.Emoji) == "" {
			return fmt.Errorf("请指定 chat_id、消息 ID 和表情 key")
		}
	case "snapshot":
		if q.Cursor != "" {
			return fmt.Errorf("该命令不支持游标翻页")
		}
	case "chats", "people":
		if q.Cursor != "" {
			if n, err := strconv.Atoi(q.Cursor); err != nil || n < 0 {
				return fmt.Errorf("分页游标无效")
			}
		}
	case "messages", "thread", "search":
		if q.Command == "search" && strings.TrimSpace(q.Term) == "" {
			return fmt.Errorf("请提供搜索关键词")
		}
		if q.Cursor != "" {
			if _, _, ok := q.PageEdge(); !ok {
				return fmt.Errorf("消息游标无效")
			}
		}
	default:
		return fmt.Errorf("未知命令，请运行 feijian --help")
	}
	return nil
}

func (q Request) PageEdge() (int64, int64, bool) {
	a, b, ok := strings.Cut(q.Cursor, ":")
	stamp, e1 := strconv.ParseInt(a, 10, 64)
	seq, e2 := strconv.ParseInt(b, 10, 64)
	return stamp, seq, ok && e1 == nil && e2 == nil && stamp >= 0 && seq > 0
}
