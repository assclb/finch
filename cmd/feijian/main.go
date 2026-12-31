// Command feijian provides strictly read-only CLI queries against Finch's local
// desktop state/cache and Feishu/Lark cloud Drive & Wiki listings.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"finch/internal/localapi"
)

const usage = `飞简 · 只读查询 CLI，结果统一为 JSON

本机聊天与焦点（走运行中的飞简桌面端，零联网副作用）：
  feijian status                         连接、缓存和待确认发送数量
  feijian context                        当前会话、话题、选中消息与草稿状态
  feijian snapshot [--limit N]           一键打包当前会话焦点、最近消息、话题与文档链接
  feijian people [关键词] [--limit N]    从本机联系人/群成员缓存反查同事 user_id 与单聊 chat_id
  feijian chats [--unread]               已加载的会话
  feijian messages [--chat ID]           最近消息（附带消息内 doc_links），默认当前会话
  feijian thread [根消息ID] [--chat ID]  话题原文及缓存回复（附带 doc_links），默认打开的话题
  feijian search "关键词"                搜索本机已缓存的消息
  feijian inspect 消息ID [--chat ID]     查看单条消息、附件摘要及 doc_links
  feijian watch [--at-me] [--ignore-muted] [--chat ID]
                                         实时订阅入站消息事件流（NDJSON，严格只读）
  feijian reply --chat ID [--reply 消息ID] [--root 话题根ID] [--in-thread] --text 内容
                                         发送受门控的引用回复（需先在飞简偏好设置中开启 AI 值守门控）
  feijian react --chat ID --id 消息ID --emoji KEY [--remove]
                                         发送受门控的表情回应（需先在飞简偏好设置中开启 AI 值守门控）

本机通用消息触发器（规则仅存本机 triggers.json，与飞简偏好设置实时同步）：
  feijian trigger list                   查看全部规则及最近执行状态
  feijian trigger logs [--limit N]       查看最近触发执行日志
  feijian trigger add --name 名称 [条件...] (--exec 命令 参数... | --webhook URL)
  feijian trigger enable|disable|rm <id> 启用、停用或删除规则
  feijian trigger on|off                 开启或关闭全局触发器开关
  feijian trigger test <id> (--msg ID [--chat ID] | --mock-text 正文 [选项...]) [--run]
                                         用历史真实消息或模拟文本试跑规则（默认 dry-run）

云盘与知识库只读清单（复用本机登录态，飞简未打开也可用，不读文档正文）：
  feijian docs list [--scope my_space|shared|star|recent] [--recursive] [--stats] [--limit N]
  feijian docs search [关键词] [--owner uid|姓名|me] [--type 类型] [--limit N] [--offset N] [--stats]
  feijian wiki spaces
  feijian wiki tree <space_id|名称|my_library> [--owner uid|姓名|me] [--depth N] [--limit N] [--stats]

本机聊天列表默认 20 条，支持 --limit 1..100 和 --cursor 上次返回的 next_cursor。
所有命令严格只读，不发消息、不改文档、不标已读、不切换窗口。`

// reorderFlags allows both "cmd arg --flag val" and "cmd --flag val arg" with Go's flag.FlagSet.
func reorderFlags(args []string, boolFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") || boolFlags[name] {
				continue
			}
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func parseLocal(args []string) (localapi.Request, error) {
	q := localapi.Request{Command: args[0]}
	fs := flag.NewFlagSet(q.Command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	boolFlags := map[string]bool{}
	switch q.Command {
	case "chats":
		fs.BoolVar(&q.Unread, "unread", false, "")
		boolFlags["unread"] = true
	case "messages", "thread", "inspect":
		fs.StringVar(&q.Chat, "chat", "", "")
	case "watch":
		fs.StringVar(&q.Chat, "chat", "", "")
		fs.BoolVar(&q.AtMeOnly, "at-me", false, "")
		fs.BoolVar(&q.IgnoreMuted, "ignore-muted", false, "")
		boolFlags["at-me"] = true
		boolFlags["ignore-muted"] = true
	case "reply":
		fs.StringVar(&q.Chat, "chat", "", "")
		fs.StringVar(&q.ReplyTo, "reply", "", "")
		fs.StringVar(&q.Root, "root", "", "")
		fs.BoolVar(&q.InThread, "in-thread", false, "")
		fs.StringVar(&q.Text, "text", "", "")
		boolFlags["in-thread"] = true
	case "react":
		fs.StringVar(&q.Chat, "chat", "", "")
		fs.StringVar(&q.ID, "id", "", "")
		fs.StringVar(&q.Emoji, "emoji", "", "")
		fs.BoolVar(&q.Remove, "remove", false, "")
		boolFlags["remove"] = true
	}
	page := q.Command == "chats" || q.Command == "messages" || q.Command == "thread" || q.Command == "search" || q.Command == "people"
	if page {
		fs.IntVar(&q.Limit, "limit", 20, "")
		fs.StringVar(&q.Cursor, "cursor", "", "")
	} else if q.Command == "snapshot" {
		fs.IntVar(&q.Limit, "limit", 20, "")
	}
	if err := fs.Parse(reorderFlags(args[1:], boolFlags)); err != nil {
		return q, err
	}
	positional := fs.Args()
	if len(positional) > 1 {
		return q, fmt.Errorf("只接受一个位置参数，搜索多个词时请加引号")
	}
	if len(positional) == 1 {
		if q.Command == "search" || q.Command == "people" {
			q.Term = positional[0]
		} else {
			q.ID = positional[0]
		}
	}
	if (page || q.Command == "snapshot") && q.Limit < 1 {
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
	dir, err := os.UserConfigDir()
	if err != nil {
		enc.Encode(localapi.Fail("unavailable", "无法定位本机配置目录"))
		return 1
	}
	root := filepath.Join(dir, "Finch")
	switch args[0] {
	case "docs", "wiki":
		reply, code := runSpaceCommand(root, args)
		if enc.Encode(reply) != nil {
			return 1
		}
		return code
	case "trigger":
		reply, code := runTriggerCommand(root, args)
		if enc.Encode(reply) != nil {
			return 1
		}
		return code
	}
	q, err := parseLocal(args)
	if err != nil {
		enc.Encode(localapi.Fail("invalid_request", err.Error()))
		return 2
	}
	if q.Command == "reply" && q.Text == "-" {
		raw, readErr := io.ReadAll(io.LimitReader(os.Stdin, 16384))
		if readErr != nil {
			enc.Encode(localapi.Fail("invalid_request", "读取标准输入失败"))
			return 2
		}
		q.Text = string(raw)
		if err := q.Validate(); err != nil {
			enc.Encode(localapi.Fail("invalid_request", err.Error()))
			return 2
		}
	}
	if q.Command == "watch" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := localapi.Watch(ctx, root, q, func(ev localapi.Event) error {
			return enc.Encode(ev)
		}); err != nil && ctx.Err() == nil {
			enc.Encode(localapi.Fail("disconnected", err.Error()))
			return 1
		}
		return 0
	}
	r := localapi.Call(root, q)
	if enc.Encode(r) != nil || !r.OK {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout)) }
