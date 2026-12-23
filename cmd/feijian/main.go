// Command feijian queries an already running desktop client.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"finch/internal/localapi"
)

const usage = `飞简 · 本机只读查询，结果为 JSON

  feijian status                       连接、缓存和待确认发送数量
  feijian context                      当前会话、话题、选中消息与草稿状态
  feijian chats [--unread]             已加载的会话
  feijian messages [--chat ID]         最近消息，默认当前会话
  feijian thread [根消息ID] [--chat ID] 话题原文及缓存回复，默认打开的话题
  feijian search "关键词"              搜索本机已缓存的消息
  feijian inspect 消息ID [--chat ID]    查看单条消息及附件摘要

列表默认 20 条，支持 --limit 1..100 和 --cursor 上次返回的 next_cursor。
仅使用运行中的飞简，不联网补拉，不切换窗口，不发送或标记已读。`

func parse(args []string) (localapi.Request, error) {
	q := localapi.Request{Command: args[0]}
	fs := flag.NewFlagSet(q.Command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch q.Command {
	case "chats":
		fs.BoolVar(&q.Unread, "unread", false, "")
	case "messages", "thread", "inspect":
		fs.StringVar(&q.Chat, "chat", "", "")
	}
	page := q.Command == "chats" || q.Command == "messages" || q.Command == "thread" || q.Command == "search"
	if page {
		fs.IntVar(&q.Limit, "limit", 20, "")
		fs.StringVar(&q.Cursor, "cursor", "", "")
	}
	rest := args[1:]
	// Support the common "search TERM --limit N" as well as flags first.
	var positional []string
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		positional = rest[:1:1]
		rest = rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return q, err
	}
	positional = append(positional, fs.Args()...)
	if len(positional) > 1 {
		return q, fmt.Errorf("只接受一个位置参数，搜索多个词时请加引号")
	}
	if len(positional) == 1 {
		if q.Command == "search" {
			q.Term = positional[0]
		} else {
			q.ID = positional[0]
		}
	}
	if page && q.Limit < 1 {
		return q, fmt.Errorf("每页条数须在 1 到 100 之间")
	}
	return q, q.Validate()
}

func run(args []string, out io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprintln(out, usage)
		return 0
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	q, err := parse(args)
	if err != nil {
		enc.Encode(localapi.Fail("invalid_request", err.Error()))
		return 2
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		enc.Encode(localapi.Fail("unavailable", "无法定位本机配置目录"))
		return 1
	}
	r := localapi.Call(filepath.Join(dir, "Finch"), q)
	if enc.Encode(r) != nil || !r.OK {
		return 1
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout)) }
