package trigger

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"finch/internal/localapi"
)

const (
	defaultExecTimeout    = 30 * time.Second
	defaultWebhookTimeout = 10 * time.Second
	defaultDedupTTL       = 600 * time.Second
	maxLogEntries         = 60
	maxConcurrentActions  = 4
)

type EvalResult struct {
	RuleID      string   `json:"rule_id"`
	RuleName    string   `json:"rule_name"`
	Matched     bool     `json:"matched"`
	Reason      string   `json:"reason,omitempty"`
	DedupKey    string   `json:"dedup_key,omitempty"`
	Matches     []string `json:"matches,omitempty"`
	ActionType  string   `json:"action_type,omitempty"`
	RenderedCmd []string `json:"rendered_cmd,omitempty"`
	WebhookURL  string   `json:"webhook_url,omitempty"`
}

func EvaluateRule(rule Rule, ev localapi.Event, gateOpen bool) EvalResult {
	res := EvalResult{
		RuleID:     rule.ID,
		RuleName:   rule.Name,
		ActionType: rule.Do.Type,
	}
	if !rule.Enabled {
		res.Reason = "规则未启用"
		return res
	}
	if ev.Type != "" && ev.Type != "message" {
		res.Reason = "非消息事件"
		return res
	}
	if rule.Guard.RequireGate && !gateOpen {
		res.Reason = "飞简 AI 值守开关未开启"
		return res
	}
	w := rule.When
	if !w.IncludeSelf && ev.FromSelf {
		res.Reason = "忽略自己发出的消息"
		return res
	}
	if w.IgnoreMuted && ev.Muted {
		res.Reason = "忽略免打扰会话"
		return res
	}
	if len(w.ChatIDs) > 0 && !slices.Contains(w.ChatIDs, ev.ChatID) {
		res.Reason = "会话 ID 不匹配"
		return res
	}
	if len(w.ChatNames) > 0 && !containsAnyFold(ev.ChatName, w.ChatNames) {
		res.Reason = "会话名称不匹配"
		return res
	}
	if len(w.SenderIDs) > 0 && !slices.Contains(w.SenderIDs, ev.SenderID) {
		res.Reason = "发送者 ID 不匹配"
		return res
	}
	if len(w.SenderNames) > 0 && !containsAnyFold(ev.SenderName, w.SenderNames) {
		res.Reason = "发送者名称不匹配"
		return res
	}
	if w.IsDirect != nil && *w.IsDirect != ev.IsDirect {
		if *w.IsDirect {
			res.Reason = "仅匹配私聊"
		} else {
			res.Reason = "仅匹配群聊"
		}
		return res
	}
	if w.AtMe && !ev.AtMe {
		res.Reason = "未 @我"
		return res
	}
	if w.SenderIsBot != nil && *w.SenderIsBot != ev.SenderIsBot {
		if *w.SenderIsBot {
			res.Reason = "仅匹配机器人发送的消息"
		} else {
			res.Reason = "仅匹配非机器人消息"
		}
		return res
	}
	if len(w.MsgTypes) > 0 && !slices.Contains(w.MsgTypes, ev.MsgType) {
		res.Reason = "消息类型不匹配"
		return res
	}
	if kw := strings.TrimSpace(w.Contains); kw != "" && !strings.Contains(strings.ToLower(ev.Content), strings.ToLower(kw)) {
		res.Reason = "正文未包含关键词"
		return res
	}
	var matches []string
	if pat := strings.TrimSpace(w.Regex); pat != "" {
		re, err := regexp.Compile(pat)
		if err != nil {
			res.Reason = "正则无效: " + err.Error()
			return res
		}
		matches = re.FindStringSubmatch(ev.Content)
		if matches == nil {
			res.Reason = "正文未匹配正则"
			return res
		}
	}

	res.Matched = true
	res.Matches = matches
	if dk := strings.TrimSpace(rule.Guard.DedupKey); dk != "" {
		res.DedupKey = rule.ID + ":" + RenderTemplate(dk, ev, matches)
	} else if ev.MsgID != "" {
		res.DedupKey = rule.ID + ":" + ev.MsgID
	}
	switch rule.Do.Type {
	case "exec":
		res.RenderedCmd = make([]string, len(rule.Do.Cmd))
		for i, arg := range rule.Do.Cmd {
			res.RenderedCmd[i] = RenderTemplate(arg, ev, matches)
		}
	case "webhook":
		res.WebhookURL = RenderTemplate(strings.TrimSpace(rule.Do.URL), ev, matches)
	}
	return res
}

func containsAnyFold(target string, patterns []string) bool {
	lower := strings.ToLower(strings.TrimSpace(target))
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" && strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

var templateVarPattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.]+)\s*\}\}`)

// RenderTemplate expands {{var}} placeholders against ev and regex matches.
func RenderTemplate(tpl string, ev localapi.Event, matches []string) string {
	if !strings.Contains(tpl, "{{") {
		return tpl
	}
	return templateVarPattern.ReplaceAllStringFunc(tpl, func(raw string) string {
		sub := templateVarPattern.FindStringSubmatch(raw)
		if len(sub) < 2 {
			return raw
		}
		key := sub[1]
		switch key {
		case "content":
			return ev.Content
		case "chat_id":
			return ev.ChatID
		case "chat_name":
			return ev.ChatName
		case "sender_id":
			return ev.SenderID
		case "sender_name":
			return ev.SenderName
		case "msg_id":
			return ev.MsgID
		case "msg_type":
			return strconv.Itoa(ev.MsgType)
		case "links":
			return strings.Join(ev.Links, "\n")
		}
		if idxStr, ok := strings.CutPrefix(key, "links."); ok {
			if idx, err := strconv.Atoi(idxStr); err == nil && idx >= 0 && idx < len(ev.Links) {
				return ev.Links[idx]
			}
			return ""
		}
		if idxStr, ok := strings.CutPrefix(key, "match."); ok {
			if idx, err := strconv.Atoi(idxStr); err == nil && idx >= 0 && idx < len(matches) {
				return matches[idx]
			}
			return ""
		}
		return raw
	})
}

// Execute runs an already-matched rule once and returns a structured log entry.
func Execute(ctx context.Context, rule Rule, res EvalResult, ev localapi.Event) LogEntry {
	start := time.Now()
	entry := LogEntry{
		At:         start.Unix(),
		RuleID:     rule.ID,
		RuleName:   rule.Name,
		ChatID:     ev.ChatID,
		ChatName:   ev.ChatName,
		MsgID:      ev.MsgID,
		ActionType: rule.Do.Type,
	}
	switch rule.Do.Type {
	case "exec":
		timeout := defaultExecTimeout
		if rule.Do.TimeoutSec > 0 {
			timeout = time.Duration(rule.Do.TimeoutSec) * time.Second
		}
		ectx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if len(res.RenderedCmd) == 0 || strings.TrimSpace(res.RenderedCmd[0]) == "" {
			entry.Error = "命令为空"
			entry.DurationMs = time.Since(start).Milliseconds()
			return entry
		}
		cmd := exec.CommandContext(ectx, res.RenderedCmd[0], res.RenderedCmd[1:]...)
		if dir := strings.TrimSpace(rule.Do.Dir); dir != "" {
			cmd.Dir = dir
		}
		cmd.Env = augmentedEnv(os.Environ())
		if rawEv, err := json.Marshal(ev); err == nil {
			cmd.Stdin = bytes.NewReader(rawEv)
		}
		var combined bytes.Buffer
		cmd.Stdout = &combined
		cmd.Stderr = &combined
		err := cmd.Run()
		entry.DurationMs = time.Since(start).Milliseconds()
		out := strings.TrimSpace(combined.String())
		if len(out) > 400 {
			out = out[:400] + "…"
		}
		entry.Output = out
		if err != nil {
			entry.Error = err.Error()
			return entry
		}
		entry.OK = true
		return entry

	case "webhook":
		timeout := defaultWebhookTimeout
		if rule.Do.TimeoutSec > 0 {
			timeout = time.Duration(rule.Do.TimeoutSec) * time.Second
		}
		wctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		payload := map[string]any{
			"rule_id":   rule.ID,
			"rule_name": rule.Name,
			"event":     ev,
			"matches":   res.Matches,
		}
		body, err := json.Marshal(payload)
		if err != nil {
			entry.Error = err.Error()
			entry.DurationMs = time.Since(start).Milliseconds()
			return entry
		}
		req, err := http.NewRequestWithContext(wctx, http.MethodPost, res.WebhookURL, bytes.NewReader(body))
		if err != nil {
			entry.Error = err.Error()
			entry.DurationMs = time.Since(start).Milliseconds()
			return entry
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range rule.Do.Headers {
			if strings.TrimSpace(k) != "" {
				req.Header.Set(k, RenderTemplate(v, ev, res.Matches))
			}
		}
		resp, err := (&http.Client{}).Do(req)
		entry.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			entry.Error = err.Error()
			return entry
		}
		defer resp.Body.Close()
		rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		entry.Output = strings.TrimSpace(string(rawResp))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			entry.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
			return entry
		}
		entry.OK = true
		return entry

	default:
		entry.Error = "不支持的动作类型: " + rule.Do.Type
		entry.DurationMs = time.Since(start).Milliseconds()
		return entry
	}
}

// augmentedEnv ensures GUI-launched macOS apps can still locate user CLIs
// such as relay, feijian, node, and homebrew tools.
func augmentedEnv(base []string) []string {
	home, _ := os.UserHomeDir()
	extra := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home != "" {
		extra = append([]string{
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "go", "bin"),
		}, extra...)
	}
	out := slices.Clone(base)
	pathIdx := -1
	curPath := ""
	for i, kv := range out {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathIdx = i
			curPath = v
			break
		}
	}
	parts := filepath.SplitList(curPath)
	for _, dir := range extra {
		if dir != "" && !slices.Contains(parts, dir) {
			parts = append(parts, dir)
		}
	}
	joined := "PATH=" + strings.Join(parts, string(os.PathListSeparator))
	if pathIdx >= 0 {
		out[pathIdx] = joined
	} else {
		out = append(out, joined)
	}
	return out
}

// Runner manages trigger config, deduplication, cooldown, bounded async
// execution, and recent trigger logs inside the host process.
type Runner struct {
	root     string
	onChange func()
	ctx      context.Context
	cancel   context.CancelFunc
	slots    chan struct{}

	mu        sync.Mutex
	cfg       Config
	dedup     map[string]time.Time
	cooldowns map[string]time.Time
	logs      []LogEntry
	wg        sync.WaitGroup
}

func NewRunner(root string, onChange func()) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{
		root:      root,
		onChange:  onChange,
		ctx:       ctx,
		cancel:    cancel,
		slots:     make(chan struct{}, maxConcurrentActions),
		cfg:       DefaultConfig(),
		dedup:     make(map[string]time.Time),
		cooldowns: make(map[string]time.Time),
	}
	_ = r.Reload()
	r.loadLogs()
	return r
}

func (r *Runner) Wait() {
	r.wg.Wait()
}

func (r *Runner) Close() {
	r.cancel()
	r.wg.Wait()
}

func (r *Runner) Reload() error {
	cfg, err := Load(r.root)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.cfg = cfg
	r.mu.Unlock()
	if r.onChange != nil {
		r.onChange()
	}
	return nil
}

func (r *Runner) Config() Config {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := r.cfg
	cp.Rules = slices.Clone(r.cfg.Rules)
	return cp
}

func (r *Runner) SaveConfig(cfg Config) error {
	if err := Save(r.root, cfg); err != nil {
		return err
	}
	r.mu.Lock()
	r.cfg = cfg
	r.mu.Unlock()
	if r.onChange != nil {
		r.onChange()
	}
	return nil
}

func (r *Runner) Logs(limit int) []LogEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	if limit <= 0 || limit > len(r.logs) {
		limit = len(r.logs)
	}
	// Return newest first.
	out := make([]LogEntry, 0, limit)
	for i := len(r.logs) - 1; i >= len(r.logs)-limit; i-- {
		out = append(out, r.logs[i])
	}
	return out
}

func (r *Runner) Dispatch(ev localapi.Event, gateOpen bool) {
	if ev.Type != "message" || (ev.Mode != "" && ev.Mode != "live") {
		return
	}
	cfg := r.Config()
	if !cfg.Enabled || len(cfg.Rules) == 0 {
		return
	}
	now := time.Now()
	for _, rule := range cfg.Rules {
		res := EvaluateRule(rule, ev, gateOpen)
		if !res.Matched {
			continue
		}
		if !r.acquireGuard(rule, res.DedupKey, now) {
			continue
		}
		ruleCopy := rule
		resCopy := res
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			select {
			case r.slots <- struct{}{}:
				defer func() { <-r.slots }()
			case <-r.ctx.Done():
				return
			}
			entry := Execute(r.ctx, ruleCopy, resCopy, ev)
			r.recordLog(entry)
		}()
	}
}

func (r *Runner) acquireGuard(rule Rule, dedupKey string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, exp := range r.dedup {
		if now.After(exp) {
			delete(r.dedup, k)
		}
	}
	if dedupKey != "" {
		if exp, exists := r.dedup[dedupKey]; exists && now.Before(exp) {
			return false
		}
		ttl := defaultDedupTTL
		if rule.Guard.DedupTTLSec > 0 {
			ttl = time.Duration(rule.Guard.DedupTTLSec) * time.Second
		}
		r.dedup[dedupKey] = now.Add(ttl)
	}
	if rule.Guard.CooldownSec > 0 {
		if last, ok := r.cooldowns[rule.ID]; ok && now.Sub(last) < time.Duration(rule.Guard.CooldownSec)*time.Second {
			return false
		}
		r.cooldowns[rule.ID] = now
	}
	return true
}

func (r *Runner) recordLog(entry LogEntry) {
	r.mu.Lock()
	r.logs = append(r.logs, entry)
	if len(r.logs) > maxLogEntries {
		r.logs = r.logs[len(r.logs)-maxLogEntries:]
	}
	snapshot := slices.Clone(r.logs)
	r.mu.Unlock()
	_ = writeLogFile(r.root, snapshot)
	if r.onChange != nil {
		r.onChange()
	}
}

func (r *Runner) loadLogs() {
	entries := ReadLogs(r.root, maxLogEntries)
	// ReadLogs returns newest-first; store oldest-first internally.
	slices.Reverse(entries)
	r.mu.Lock()
	r.logs = entries
	r.mu.Unlock()
}

func writeLogFile(root string, entries []LogEntry) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for _, e := range entries {
		_ = enc.Encode(e)
	}
	path := LogPath(root)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadLogs reads up to limit recent trigger log entries from disk (newest first).
func ReadLogs(root string, limit int) []LogEntry {
	f, err := os.Open(LogPath(root))
	if err != nil {
		return nil
	}
	defer f.Close()
	var all []LogEntry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for scanner.Scan() {
		var e LogEntry
		if json.Unmarshal(scanner.Bytes(), &e) == nil && e.RuleID != "" {
			all = append(all, e)
		}
	}
	if limit <= 0 || limit > len(all) {
		limit = len(all)
	}
	out := make([]LogEntry, 0, limit)
	for i := len(all) - 1; i >= len(all)-limit; i-- {
		out = append(out, all[i])
	}
	return out
}
