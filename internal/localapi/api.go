// Package localapi is the read-only protocol shared by the app and its CLI.
// It deliberately has no dependency on MyGo, SQLite or the account client.
package localapi

import (
	"fmt"
	"strconv"
	"strings"
)

type Request struct {
	Command string `json:"command"`
	Chat    string `json:"chat,omitempty"`
	ID      string `json:"id,omitempty"`
	Term    string `json:"term,omitempty"`
	Unread  bool   `json:"unread,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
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
	if q.Limit < 0 || q.Limit > 100 || len(q.Term) > 1024 || len(q.Chat) > 256 || len(q.ID) > 256 {
		return fmt.Errorf("每页最多 100 条，关键词最长 1024 字节")
	}
	if q.Unread && q.Command != "chats" ||
		q.Term != "" && q.Command != "search" && q.Command != "people" ||
		q.Chat != "" && q.Command != "messages" && q.Command != "thread" && q.Command != "inspect" ||
		q.ID != "" && q.Command != "thread" && q.Command != "inspect" {
		return fmt.Errorf("参数与命令不匹配")
	}
	switch q.Command {
	case "status", "context", "inspect":
		if q.Limit != 0 || q.Cursor != "" {
			return fmt.Errorf("该命令不支持分页")
		}
		if q.Command == "inspect" && strings.TrimSpace(q.ID) == "" {
			return fmt.Errorf("请指定消息 ID")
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
