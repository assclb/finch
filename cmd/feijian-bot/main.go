// Command feijian-bot is an optional, standalone local auto-responder for Finch.
// Start it when needed and stop with Ctrl+C; it only acts on whitelisted chats
// when genuinely @mentioned and while Finch's manual AI gate is enabled.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"finch/internal/localapi"
)

func main() {
	log.SetFlags(log.Ltime)
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatalf("无法定位本机配置目录: %v", err)
	}
	finchRoot := filepath.Join(configDir, "Finch")
	defaultCfgPath := filepath.Join(finchRoot, "bot.json")

	var (
		cfgPath        string
		engineOverride string
		initOnly       bool
		guardHook      bool
	)
	flag.StringVar(&cfgPath, "config", defaultCfgPath, "值守配置文件路径")
	flag.StringVar(&engineOverride, "engine", "", "临时覆盖引擎：gemini-neon 或 gpt-6.3-astra")
	flag.BoolVar(&initOnly, "init", false, "仅生成默认配置模板后退出")
	flag.BoolVar(&guardHook, "guard-hook", false, "内部使用：作为 agy PreToolUse 安全网关裁判")
	flag.Parse()

	if guardHook {
		os.Exit(RunGuardHook(cfgPath, os.Stdin, os.Stdout))
	}

	cfg, created, err := LoadOrInitConfig(cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if engineOverride != "" {
		cfg.Engine = engineOverride
		if err := cfg.normalize(); err != nil {
			log.Fatalf("参数错误: %v", err)
		}
	}
	if created {
		log.Printf("已生成默认配置模板：%s", cfgPath)
		log.Printf("请先用 `feijian chats` 查出群 chat_id 填入 whitelist.chats 后再启动。")
		if initOnly {
			return
		}
	}
	if initOnly {
		log.Printf("配置文件已存在：%s", cfgPath)
		return
	}

	exePath, _ := os.Executable()
	sandboxDir, cleanupSandbox, err := PrepareSandboxDir(exePath, cfgPath, cfg.AllowPlaybook)
	if err != nil {
		log.Fatalf("初始化隔离沙箱失败: %v", err)
	}
	defer cleanupSandbox()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner := newBotRunner(finchRoot, cfgPath, engineOverride, cfg, sandboxDir)
	log.Printf("feijian-bot 已启动 | 引擎=%s | 并发=%d | Playbook只读=%v | 白名单群=%d | 配置文件=%s",
		EngineDisplayName(cfg.Engine), cfg.MaxConcurrency, cfg.AllowPlaybook, len(cfg.Whitelist.Chats), cfgPath)
	if len(cfg.Whitelist.Chats) == 0 {
		log.Printf("提示：当前 whitelist.chats 为空，所有群消息都会被跳过。编辑 %s 即可自动热加载。", cfgPath)
	}

	runner.Run(ctx)
	log.Printf("feijian-bot 已停止。")
}

type botRunner struct {
	finchRoot      string
	cfgPath        string
	engineOverride string
	sandboxDir     string

	mu         sync.Mutex
	cfg        Config
	cfgModTime time.Time
	gateOpen   bool
	cooldowns  map[string]time.Time
	seenMsgIDs map[string]time.Time

	queue chan localapi.Event
}

func newBotRunner(finchRoot, cfgPath, engineOverride string, cfg Config, sandboxDir string) *botRunner {
	var mod time.Time
	if info, err := os.Stat(cfgPath); err == nil {
		mod = info.ModTime()
	}
	return &botRunner{
		finchRoot:      finchRoot,
		cfgPath:        cfgPath,
		engineOverride: engineOverride,
		sandboxDir:     sandboxDir,
		cfg:            cfg,
		cfgModTime:     mod,
		cooldowns:      make(map[string]time.Time),
		seenMsgIDs:     make(map[string]time.Time),
		queue:          make(chan localapi.Event, cfg.MaxQueue),
	}
}

func (b *botRunner) currentConfig() Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	if info, err := os.Stat(b.cfgPath); err == nil && info.ModTime().After(b.cfgModTime) {
		if fresh, _, err := LoadOrInitConfig(b.cfgPath); err == nil {
			if b.engineOverride != "" {
				fresh.Engine = b.engineOverride
				_ = fresh.normalize()
			}
			b.cfg = fresh
			b.cfgModTime = info.ModTime()
			log.Printf("配置已热加载 | 引擎=%s | 白名单群=%d | 白名单人=%d",
				EngineDisplayName(fresh.Engine), len(fresh.Whitelist.Chats), len(fresh.Whitelist.Users))
		}
	}
	return b.cfg
}

func (b *botRunner) setGate(open bool) {
	b.mu.Lock()
	prev := b.gateOpen
	b.gateOpen = open
	b.mu.Unlock()
	if prev != open {
		if open {
			log.Printf("飞简 AI 值守门控已开启，开始响应白名单 @我 消息。")
		} else {
			log.Printf("飞简 AI 值守门控已关闭，暂停自动回复。")
		}
	}
}

func (b *botRunner) isGateOpen() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.gateOpen
}

func (b *botRunner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	workers := b.cfg.MaxConcurrency
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case ev := <-b.queue:
					b.handleMessage(ctx, ev)
				}
			}
		}(i + 1)
	}

	b.watchLoop(ctx)
	wg.Wait()
}

func (b *botRunner) watchLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		err := localapi.Watch(ctx, b.finchRoot, localapi.Request{Command: "watch", AtMeOnly: true}, func(ev localapi.Event) error {
			switch ev.Type {
			case "ready":
				b.mu.Lock()
				b.gateOpen = ev.GateOpen
				b.mu.Unlock()
				if ev.GateOpen {
					log.Printf("已连接飞简（mode=%s），AI 值守门控已开启，等待白名单 @我 消息…", ev.Mode)
				} else {
					log.Printf("已连接飞简（mode=%s），当前门控关闭——请在飞简 ⌘, 偏好设置开启「允许本机 AI 值守回复」。", ev.Mode)
				}
			case "gate":
				b.setGate(ev.GateOpen)
			case "message":
				b.enqueue(ev)
			}
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		log.Printf("与飞简事件流断开（%v），2 秒后自动重连…", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (b *botRunner) enqueue(ev localapi.Event) {
	cfg := b.currentConfig()
	if !b.isGateOpen() {
		return
	}
	ok, reason := ShouldTrigger(cfg, ev)
	if !ok {
		log.Printf("跳过消息 [%s/%s]：%s", firstNonEmpty(ev.ChatName, ev.ChatID), firstNonEmpty(ev.SenderName, ev.SenderID), reason)
		return
	}
	now := time.Now()
	cooldownKey := ev.ChatID + ":" + ev.SenderID

	b.mu.Lock()
	for id, ts := range b.seenMsgIDs {
		if now.Sub(ts) > 10*time.Minute {
			delete(b.seenMsgIDs, id)
		}
	}
	if _, dup := b.seenMsgIDs[ev.MsgID]; dup {
		b.mu.Unlock()
		return
	}
	if cfg.CooldownSec > 0 {
		if last, ok := b.cooldowns[cooldownKey]; ok && now.Sub(last) < time.Duration(cfg.CooldownSec)*time.Second {
			b.mu.Unlock()
			log.Printf("跳过消息 [%s/%s]：冷却中（%ds）", firstNonEmpty(ev.ChatName, ev.ChatID), firstNonEmpty(ev.SenderName, ev.SenderID), cfg.CooldownSec)
			return
		}
	}
	b.seenMsgIDs[ev.MsgID] = now
	b.cooldowns[cooldownKey] = now
	b.mu.Unlock()

	select {
	case b.queue <- ev:
		log.Printf("入队处理 [%s] %s：%s", firstNonEmpty(ev.ChatName, ev.ChatID), firstNonEmpty(ev.SenderName, ev.SenderID), truncateRunes(collapseSpaces(ev.Content), 60))
	default:
		log.Printf("告警：任务队列已满（%d），丢弃来自 [%s] 的触发消息", cap(b.queue), firstNonEmpty(ev.ChatName, ev.ChatID))
	}
}

func (b *botRunner) sendReaction(chatID, msgID, emoji string, remove bool) bool {
	if strings.TrimSpace(chatID) == "" || strings.TrimSpace(msgID) == "" || strings.TrimSpace(emoji) == "" {
		return false
	}
	rep := localapi.Call(b.finchRoot, localapi.Request{
		Command: "react",
		Chat:    chatID,
		ID:      msgID,
		Emoji:   emoji,
		Remove:  remove,
	})
	if !rep.OK {
		log.Printf("表情回应失败 [%s/%s %s remove=%v]：[%s] %s", chatID, msgID, emoji, remove, rep.Code, rep.Error)
		return false
	}
	return true
}

func (b *botRunner) handleMessage(ctx context.Context, ev localapi.Event) {
	cfg := b.currentConfig()
	if !b.isGateOpen() {
		return
	}
	// Mark the triggering message as "processing" right away.
	markedProcessing := b.sendReaction(ev.ChatID, ev.MsgID, cfg.ProcessingEmoji, false)
	replied := false
	defer func() {
		if markedProcessing && !replied && b.isGateOpen() {
			b.sendReaction(ev.ChatID, ev.MsgID, cfg.ProcessingEmoji, true)
		}
	}()

	history := b.fetchChatContext(ev, cfg.ContextMessages)
	var tickets []TicketSummary
	if cfg.AllowTicketQuery {
		texts := []string{ev.Content}
		for i := len(history) - 1; i >= 0 && len(texts) < 6; i-- {
			texts = append(texts, history[i].Content)
		}
		refs := ExtractTicketRefs(texts...)
		if len(refs) > 0 {
			log.Printf("预取只读工单：%v", refs)
			tickets = FetchTicketSummaries(ctx, cfg.TicketScript, refs)
		}
	}

	prompt := BuildPrompt(cfg, ev, history, tickets)
	raw, err := RunEngine(ctx, cfg, b.sandboxDir, prompt)
	if err != nil {
		log.Printf("生成回复失败 [%s]：%v", firstNonEmpty(ev.ChatName, ev.ChatID), err)
		return
	}
	finalText, blocked := SanitizeAndCheckOutput(raw, cfg.MaxReplyChars, cfg.Engine)
	if blocked != "" {
		log.Printf("[安全拦截] 已阻止发送至 [%s]：%s", firstNonEmpty(ev.ChatName, ev.ChatID), blocked)
		return
	}
	if !b.isGateOpen() {
		log.Printf("飞简门控已关闭，取消发送至 [%s]", firstNonEmpty(ev.ChatName, ev.ChatID))
		return
	}
	// Add the DONE reaction right before delivering the reply.
	b.sendReaction(ev.ChatID, ev.MsgID, cfg.DoneEmoji, false)
	rep := localapi.Call(b.finchRoot, localapi.Request{
		Command:  "reply",
		Chat:     ev.ChatID,
		ReplyTo:  ev.MsgID,
		Root:     ev.RootID,
		InThread: ev.ThreadOnly && ev.RootID != "",
		Text:     finalText,
	})
	if !rep.OK {
		log.Printf("发送回复失败 [%s]：[%s] %s", firstNonEmpty(ev.ChatName, ev.ChatID), rep.Code, rep.Error)
		return
	}
	replied = true
	log.Printf("已引用回复 [%s/%s]（%s）：%s",
		firstNonEmpty(ev.ChatName, ev.ChatID),
		firstNonEmpty(ev.SenderName, ev.SenderID),
		EngineDisplayName(cfg.Engine),
		truncateRunes(collapseSpaces(finalText), 80))
}

func (b *botRunner) fetchChatContext(ev localapi.Event, limit int) []ContextMessage {
	if ev.ThreadOnly && ev.RootID != "" {
		rep := localapi.Call(b.finchRoot, localapi.Request{
			Command: "thread",
			Chat:    ev.ChatID,
			ID:      ev.RootID,
			Limit:   limit,
		})
		if msgs := decodeQueryMessages(rep, ev.MsgID); len(msgs) > 0 {
			return msgs
		}
	}
	rep := localapi.Call(b.finchRoot, localapi.Request{
		Command: "messages",
		Chat:    ev.ChatID,
		Limit:   limit,
	})
	return decodeQueryMessages(rep, ev.MsgID)
}

func decodeQueryMessages(rep localapi.Reply, excludeMsgID string) []ContextMessage {
	if !rep.OK || rep.Data == nil {
		return nil
	}
	raw, err := json.Marshal(rep.Data)
	if err != nil {
		return nil
	}
	type msgRow struct {
		ID        string `json:"message_id"`
		Sender    string `json:"sender"`
		Direction string `json:"direction"`
		Text      string `json:"text"`
		Created   int64  `json:"created"`
		Removed   bool   `json:"removed"`
	}
	var payload struct {
		Root     *msgRow  `json:"root"`
		Messages []msgRow `json:"messages"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	var out []ContextMessage
	appendRow := func(r msgRow) {
		if r.Removed || r.ID == excludeMsgID || strings.TrimSpace(r.Text) == "" {
			return
		}
		out = append(out, ContextMessage{
			MsgID:      r.ID,
			SenderName: r.Sender,
			Direction:  r.Direction,
			Content:    r.Text,
			Created:    r.Created,
		})
	}
	if payload.Root != nil {
		appendRow(*payload.Root)
	}
	for _, r := range payload.Messages {
		appendRow(r)
	}
	return out
}
