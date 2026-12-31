package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"finch/internal/localapi"
	"finch/internal/trigger"
)

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }
func (m *multiStringFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*m = append(*m, part)
		}
	}
	return nil
}

type multiIntFlag []int

func (m *multiIntFlag) String() string { return fmt.Sprint([]int(*m)) }
func (m *multiIntFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return fmt.Errorf("无效的消息类型 %q", part)
		}
		*m = append(*m, n)
	}
	return nil
}

func runTriggerCommand(root string, args []string) (localapi.Reply, int) {
	if len(args) < 2 || args[1] == "--help" || args[1] == "-h" || args[1] == "help" {
		return localapi.Reply{
			OK:    true,
			Scope: "local_config",
			Data: map[string]any{
				"usage": []string{
					"feijian trigger list",
					"feijian trigger logs [--limit N]",
					"feijian trigger on | off",
					"feijian trigger add --name 名称 [条件标志...] (--exec 命令 参数... | --webhook URL)",
					"feijian trigger enable <id> | disable <id> | rm <id>",
					"feijian trigger test <id> (--msg <消息ID> [--chat <会话ID>] | --mock-text <正文> [mock选项...]) [--run]",
				},
				"template_vars": []string{"{{content}}", "{{chat_id}}", "{{chat_name}}", "{{sender_id}}", "{{sender_name}}", "{{msg_id}}", "{{msg_type}}", "{{links.0}}", "{{links}}", "{{match.1}}"},
			},
		}, 0
	}

	sub := args[1]
	rest := args[2:]

	switch sub {
	case "list":
		cfg, err := trigger.Load(root)
		if err != nil {
			return localapi.Fail("invalid_config", err.Error()), 1
		}
		latest := map[string]trigger.LogEntry{}
		for _, entry := range trigger.ReadLogs(root, 60) {
			if _, ok := latest[entry.RuleID]; !ok {
				latest[entry.RuleID] = entry
			}
		}
		return localapi.Reply{
			OK:    true,
			Scope: "local_config",
			Data: map[string]any{
				"enabled":     cfg.Enabled,
				"config_path": trigger.ConfigPath(root),
				"rules":       cfg.Rules,
				"latest_logs": latest,
			},
		}, 0

	case "logs":
		fs := flag.NewFlagSet("trigger logs", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		limit := 20
		fs.IntVar(&limit, "limit", 20, "")
		if err := fs.Parse(rest); err != nil {
			return localapi.Fail("invalid_request", err.Error()), 2
		}
		if limit < 1 || limit > 100 {
			return localapi.Fail("invalid_request", "limit 须在 1..100 之间"), 2
		}
		logs := trigger.ReadLogs(root, limit)
		if logs == nil {
			logs = []trigger.LogEntry{}
		}
		return localapi.Reply{
			OK:    true,
			Scope: "local_config",
			Data:  map[string]any{"logs": logs},
		}, 0

	case "on", "off":
		cfg, err := trigger.Load(root)
		if err != nil {
			return localapi.Fail("invalid_config", err.Error()), 1
		}
		cfg.Enabled = sub == "on"
		if err := trigger.Save(root, cfg); err != nil {
			return localapi.Fail("save_failed", err.Error()), 1
		}
		reloaded := notifyTriggerReload(root)
		return localapi.Reply{
			OK:    true,
			Scope: "local_config",
			Data: map[string]any{
				"enabled":  cfg.Enabled,
				"reloaded": reloaded,
			},
		}, 0

	case "enable", "disable", "rm":
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
			return localapi.Fail("invalid_request", "请指定规则 ID"), 2
		}
		targetID := strings.TrimSpace(rest[0])
		cfg, err := trigger.Load(root)
		if err != nil {
			return localapi.Fail("invalid_config", err.Error()), 1
		}
		idx := -1
		for i, r := range cfg.Rules {
			if r.ID == targetID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return localapi.Fail("not_found", "未找到规则: "+targetID), 1
		}
		switch sub {
		case "enable":
			cfg.Rules[idx].Enabled = true
		case "disable":
			cfg.Rules[idx].Enabled = false
		case "rm":
			cfg.Rules = append(cfg.Rules[:idx], cfg.Rules[idx+1:]...)
		}
		if err := trigger.Save(root, cfg); err != nil {
			return localapi.Fail("save_failed", err.Error()), 1
		}
		reloaded := notifyTriggerReload(root)
		return localapi.Reply{
			OK:    true,
			Scope: "local_config",
			Data: map[string]any{
				"id":       targetID,
				"action":   sub,
				"rules":    len(cfg.Rules),
				"reloaded": reloaded,
			},
		}, 0

	case "add":
		return runTriggerAdd(root, rest)

	case "test":
		return runTriggerTest(root, rest)

	default:
		return localapi.Fail("invalid_request", "未知 trigger 子命令: "+sub), 2
	}
}

func runTriggerAdd(root string, args []string) (localapi.Reply, int) {
	// Split at "--exec" so downstream command flags (e.g. --host, --bot, --prompt)
	// are captured verbatim as argv without colliding with trigger's own flags.
	var flagArgs, execCmd []string
	for i, a := range args {
		if a == "--exec" {
			flagArgs = args[:i]
			execCmd = args[i+1:]
			break
		}
	}
	if execCmd == nil {
		flagArgs = args
	}

	fs := flag.NewFlagSet("trigger add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		id, name, contains, regex, dedup, dir, webhook string
		chats, chatNames, senders, senderNames         multiStringFlag
		msgTypes                                       multiIntFlag
		direct, group, atMe, botOnly, ignoreMuted      bool
		includeSelf, requireGate                       bool
		dedupTTL, cooldown, timeoutSec                 int
	)
	fs.StringVar(&id, "id", "", "")
	fs.StringVar(&name, "name", "", "")
	fs.Var(&chats, "chat", "")
	fs.Var(&chatNames, "chat-name", "")
	fs.Var(&senders, "sender", "")
	fs.Var(&senderNames, "sender-name", "")
	fs.Var(&msgTypes, "msg-type", "")
	fs.BoolVar(&direct, "direct", false, "")
	fs.BoolVar(&group, "group", false, "")
	fs.BoolVar(&atMe, "at-me", false, "")
	fs.BoolVar(&botOnly, "bot", false, "")
	fs.StringVar(&contains, "contains", "", "")
	fs.StringVar(&regex, "regex", "", "")
	fs.BoolVar(&ignoreMuted, "ignore-muted", false, "")
	fs.BoolVar(&includeSelf, "include-self", false, "")
	fs.StringVar(&dedup, "dedup", "", "")
	fs.IntVar(&dedupTTL, "dedup-ttl", 0, "")
	fs.IntVar(&cooldown, "cooldown", 0, "")
	fs.BoolVar(&requireGate, "require-gate", false, "")
	fs.StringVar(&dir, "dir", "", "")
	fs.StringVar(&webhook, "webhook", "", "")
	fs.IntVar(&timeoutSec, "timeout", 0, "")

	boolFlags := map[string]bool{
		"direct": true, "group": true, "at-me": true, "bot": true,
		"ignore-muted": true, "include-self": true, "require-gate": true,
	}
	if err := fs.Parse(reorderFlags(flagArgs, boolFlags)); err != nil {
		return localapi.Fail("invalid_request", err.Error()), 2
	}
	if direct && group {
		return localapi.Fail("invalid_request", "--direct 与 --group 不能同时设置"), 2
	}
	if strings.TrimSpace(id) == "" {
		id = trigger.NewID()
	}
	rule := trigger.Rule{
		ID:      strings.TrimSpace(id),
		Name:    strings.TrimSpace(name),
		Enabled: true,
		When: trigger.Match{
			ChatIDs:     chats,
			ChatNames:   chatNames,
			SenderIDs:   senders,
			SenderNames: senderNames,
			AtMe:        atMe,
			MsgTypes:    msgTypes,
			Contains:    strings.TrimSpace(contains),
			Regex:       strings.TrimSpace(regex),
			IgnoreMuted: ignoreMuted,
			IncludeSelf: includeSelf,
		},
		Guard: trigger.Guard{
			DedupKey:    strings.TrimSpace(dedup),
			DedupTTLSec: dedupTTL,
			CooldownSec: cooldown,
			RequireGate: requireGate,
		},
	}
	if direct {
		v := true
		rule.When.IsDirect = &v
	} else if group {
		v := false
		rule.When.IsDirect = &v
	}
	if botOnly {
		v := true
		rule.When.SenderIsBot = &v
	}
	if strings.TrimSpace(webhook) != "" {
		if len(execCmd) > 0 {
			return localapi.Fail("invalid_request", "--exec 与 --webhook 不能同时指定"), 2
		}
		rule.Do = trigger.Action{
			Type:       "webhook",
			URL:        strings.TrimSpace(webhook),
			TimeoutSec: timeoutSec,
		}
	} else {
		rule.Do = trigger.Action{
			Type:       "exec",
			Cmd:        execCmd,
			Dir:        strings.TrimSpace(dir),
			TimeoutSec: timeoutSec,
		}
	}
	if err := rule.Validate(); err != nil {
		return localapi.Fail("invalid_request", err.Error()), 2
	}

	cfg, err := trigger.Load(root)
	if err != nil {
		return localapi.Fail("invalid_config", err.Error()), 1
	}
	replaced := false
	for i := range cfg.Rules {
		if cfg.Rules[i].ID == rule.ID {
			cfg.Rules[i] = rule
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Rules = append(cfg.Rules, rule)
	}
	if err := trigger.Save(root, cfg); err != nil {
		return localapi.Fail("save_failed", err.Error()), 1
	}
	reloaded := notifyTriggerReload(root)
	return localapi.Reply{
		OK:    true,
		Scope: "local_config",
		Data: map[string]any{
			"rule":     rule,
			"replaced": replaced,
			"reloaded": reloaded,
		},
	}, 0
}

func runTriggerTest(root string, args []string) (localapi.Reply, int) {
	fs := flag.NewFlagSet("trigger test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var chatID, chatName, msgID, mockText, mockSender, mockLink string
	var mockType int
	var executeNow, mockDirect, mockAtMe, mockBot bool
	fs.StringVar(&chatID, "chat", "", "")
	fs.StringVar(&chatName, "chat-name", "", "")
	fs.StringVar(&msgID, "msg", "", "")
	fs.StringVar(&mockText, "mock-text", "", "")
	fs.StringVar(&mockSender, "mock-sender", "", "")
	fs.StringVar(&mockLink, "mock-link", "", "")
	fs.IntVar(&mockType, "mock-type", 14, "")
	fs.BoolVar(&mockDirect, "mock-direct", false, "")
	fs.BoolVar(&mockAtMe, "mock-at-me", false, "")
	fs.BoolVar(&mockBot, "mock-bot", false, "")
	fs.BoolVar(&executeNow, "run", false, "")
	boolFlags := map[string]bool{"run": true, "mock-direct": true, "mock-at-me": true, "mock-bot": true}
	if err := fs.Parse(reorderFlags(args, boolFlags)); err != nil {
		return localapi.Fail("invalid_request", err.Error()), 2
	}
	pos := fs.Args()
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return localapi.Fail("invalid_request", "请指定要测试的规则 ID"), 2
	}
	if strings.TrimSpace(msgID) == "" && strings.TrimSpace(mockText) == "" {
		return localapi.Fail("invalid_request", "请通过 --msg 指定消息 ID，或通过 --mock-text 提供模拟消息正文"), 2
	}
	ruleID := strings.TrimSpace(pos[0])
	cfg, err := trigger.Load(root)
	if err != nil {
		return localapi.Fail("invalid_config", err.Error()), 1
	}
	var rule *trigger.Rule
	for i := range cfg.Rules {
		if cfg.Rules[i].ID == ruleID {
			rule = &cfg.Rules[i]
			break
		}
	}
	if rule == nil {
		return localapi.Fail("not_found", "未找到规则: "+ruleID), 1
	}

	var ev localapi.Event
	mode := "mock"
	if strings.TrimSpace(mockText) != "" {
		var links []string
		if strings.TrimSpace(mockLink) != "" {
			links = []string{strings.TrimSpace(mockLink)}
		}
		ev = localapi.Event{
			Type:        "message",
			Mode:        "live",
			ChatID:      strings.TrimSpace(chatID),
			ChatName:    strings.TrimSpace(chatName),
			IsDirect:    mockDirect,
			MsgID:       "mock-" + strconv.FormatInt(time.Now().Unix(), 10),
			MsgType:     mockType,
			SenderName:  strings.TrimSpace(mockSender),
			SenderIsBot: mockBot,
			Content:     mockText,
			Links:       links,
			Created:     time.Now().Unix(),
			AtMe:        mockAtMe,
		}
	} else {
		rep := localapi.Call(root, localapi.Request{Command: "inspect", Chat: chatID, ID: msgID})
		if !rep.OK {
			return rep, 1
		}
		mode = rep.Mode
		ev, err = eventFromInspectReply(root, rep)
		if err != nil {
			return localapi.Fail("invalid_data", err.Error()), 1
		}
	}
	eval := trigger.EvaluateRule(*rule, ev, true)
	data := map[string]any{
		"dry_run": !executeNow,
		"event":   ev,
		"eval":    eval,
	}
	if executeNow && eval.Matched {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		entry := trigger.Execute(ctx, *rule, eval, ev)
		data["execution"] = entry
		if !entry.OK {
			return localapi.Reply{OK: false, Scope: "local_config", Code: "exec_failed", Error: entry.Error, Data: data}, 1
		}
	}
	return localapi.Reply{
		OK:    true,
		Mode:  mode,
		Scope: "local_config",
		Data:  data,
	}, 0
}

func eventFromInspectReply(root string, rep localapi.Reply) (localapi.Event, error) {
	raw, err := json.Marshal(rep.Data)
	if err != nil {
		return localapi.Event{}, err
	}
	var row struct {
		ChatID    string   `json:"chat_id"`
		MessageID string   `json:"message_id"`
		Sender    string   `json:"sender"`
		SenderID  string   `json:"sender_id"`
		Direction string   `json:"direction"`
		Text      string   `json:"text"`
		Type      int      `json:"type"`
		Created   int64    `json:"created"`
		RootID    string   `json:"root_id"`
		AtMe      bool     `json:"at_me"`
		Links     []string `json:"links"`
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		return localapi.Event{}, err
	}
	ev := localapi.Event{
		Type:       "message",
		Mode:       rep.Mode,
		ChatID:     row.ChatID,
		MsgID:      row.MessageID,
		MsgType:    row.Type,
		SenderID:   row.SenderID,
		SenderName: row.Sender,
		Content:    row.Text,
		Links:      row.Links,
		Created:    row.Created,
		RootID:     row.RootID,
		AtMe:       row.AtMe,
		FromSelf:   row.Direction == "out",
	}
	// Enrich chat name / direct flag from cached chats list when available.
	if row.ChatID != "" {
		if chatsRep := localapi.Call(root, localapi.Request{Command: "chats", Limit: 100}); chatsRep.OK && chatsRep.Data != nil {
			if b, err := json.Marshal(chatsRep.Data); err == nil {
				var chats []struct {
					ChatID   string `json:"chat_id"`
					ChatType int    `json:"chat_type"`
					Name     string `json:"name"`
					Muted    bool   `json:"muted"`
				}
				if json.Unmarshal(b, &chats) == nil {
					for _, c := range chats {
						if c.ChatID == row.ChatID {
							ev.ChatName = c.Name
							ev.ChatType = c.ChatType
							ev.IsDirect = c.ChatType == 1
							ev.Muted = c.Muted
							break
						}
					}
				}
			}
		}
	}
	return ev, nil
}

func notifyTriggerReload(root string) bool {
	rep := localapi.Call(root, localapi.Request{Command: "trigger_reload"})
	return rep.OK
}
