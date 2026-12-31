// Package trigger provides a generic, decoupled local event router for Finch.
// It matches standardized localapi.Event messages against user-defined rules
// and runs user-configured commands or webhooks with zero domain coupling.
package trigger

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	ConfigFileName = "triggers.json"
	LogFileName    = "trigger_logs.jsonl"
)

type Config struct {
	Enabled bool   `json:"enabled"`
	Rules   []Rule `json:"rules"`
}

type Rule struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	When    Match  `json:"when"`
	Guard   Guard  `json:"guard,omitempty"`
	Do      Action `json:"do"`
}

type Match struct {
	ChatIDs     []string `json:"chat_ids,omitempty"`
	ChatNames   []string `json:"chat_names,omitempty"`
	SenderIDs   []string `json:"sender_ids,omitempty"`
	SenderNames []string `json:"sender_names,omitempty"`
	IsDirect    *bool    `json:"is_direct,omitempty"`
	AtMe        bool     `json:"at_me,omitempty"`
	SenderIsBot *bool    `json:"sender_is_bot,omitempty"`
	MsgTypes    []int    `json:"msg_types,omitempty"`
	Contains    string   `json:"contains,omitempty"`
	Regex       string   `json:"regex,omitempty"`
	IgnoreMuted bool     `json:"ignore_muted,omitempty"`
	IncludeSelf bool     `json:"include_self,omitempty"`
}

type Guard struct {
	DedupKey    string `json:"dedup_key,omitempty"`
	DedupTTLSec int    `json:"dedup_ttl_sec,omitempty"`
	CooldownSec int    `json:"cooldown_sec,omitempty"`
	RequireGate bool   `json:"require_gate,omitempty"`
}

type Action struct {
	Type       string            `json:"type"` // "exec" or "webhook"
	Cmd        []string          `json:"cmd,omitempty"`
	Dir        string            `json:"dir,omitempty"`
	URL        string            `json:"url,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
}

type LogEntry struct {
	At         int64  `json:"at"`
	RuleID     string `json:"rule_id"`
	RuleName   string `json:"rule_name"`
	ChatID     string `json:"chat_id,omitempty"`
	ChatName   string `json:"chat_name,omitempty"`
	MsgID      string `json:"msg_id,omitempty"`
	ActionType string `json:"action_type"`
	OK         bool   `json:"ok"`
	DurationMs int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
}

func DefaultConfig() Config {
	return Config{Enabled: true, Rules: []Rule{}}
}

func ConfigPath(root string) string { return filepath.Join(root, ConfigFileName) }
func LogPath(root string) string    { return filepath.Join(root, LogFileName) }

func NewID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "trg-" + hex.EncodeToString(b[:])
}

func Load(root string) (Config, error) {
	data, err := os.ReadFile(ConfigPath(root))
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return DefaultConfig(), err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), fmt.Errorf("解析 %s 失败: %w", ConfigFileName, err)
	}
	if cfg.Rules == nil {
		cfg.Rules = []Rule{}
	}
	return cfg, nil
}

func Save(root string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.Rules == nil {
		cfg.Rules = []Rule{}
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := ConfigPath(root)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c Config) Validate() error {
	seen := make(map[string]bool, len(c.Rules))
	for i, r := range c.Rules {
		if err := r.Validate(); err != nil {
			return fmt.Errorf("规则 #%d (%s): %w", i+1, r.Name, err)
		}
		if seen[r.ID] {
			return fmt.Errorf("重复的规则 ID: %s", r.ID)
		}
		seen[r.ID] = true
	}
	return nil
}

func (r Rule) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("规则 ID 不能为空")
	}
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("规则名称不能为空")
	}
	if strings.TrimSpace(r.When.Regex) != "" {
		if _, err := regexp.Compile(r.When.Regex); err != nil {
			return fmt.Errorf("正则表达式无效: %w", err)
		}
	}
	if r.Guard.DedupTTLSec < 0 || r.Guard.CooldownSec < 0 {
		return errors.New("去重时间与冷却秒数不能为负数")
	}
	switch r.Do.Type {
	case "exec":
		if len(r.Do.Cmd) == 0 || strings.TrimSpace(r.Do.Cmd[0]) == "" {
			return errors.New("exec 动作必须提供可执行命令")
		}
	case "webhook":
		u := strings.TrimSpace(r.Do.URL)
		if !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
			return errors.New("webhook URL 必须以 http:// 或 https:// 开头")
		}
	default:
		return fmt.Errorf("不支持的动作类型 %q（可选 exec 或 webhook）", r.Do.Type)
	}
	if r.Do.TimeoutSec < 0 || r.Do.TimeoutSec > 300 {
		return errors.New("动作超时须在 0..300 秒之间")
	}
	return nil
}

// ParseCommandLine splits a command string into argv tokens with shell-like
// single/double quote support, without invoking a shell.
func ParseCommandLine(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	var quote byte
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
				continue
			}
			if quote == '"' && ch == '\\' && i+1 < len(line) {
				next := line[i+1]
				if next == '"' || next == '\\' {
					cur.WriteByte(next)
					i++
					continue
				}
				if next == 'n' {
					cur.WriteByte('\n')
					i++
					continue
				}
			}
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case ' ', '\t', '\n', '\r':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'', '"':
			quote = ch
			inToken = true
		case '\\':
			if i+1 < len(line) {
				i++
				cur.WriteByte(line[i])
				inToken = true
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, errors.New("命令中存在未闭合的引号")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

// FormatCommandLine formats an argv slice back into a single editable line.
func FormatCommandLine(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n\r\"'\\") {
			escaped := strings.ReplaceAll(a, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			escaped = strings.ReplaceAll(escaped, "\n", `\n`)
			out[i] = `"` + escaped + `"`
		} else {
			out[i] = a
		}
	}
	return strings.Join(out, " ")
}
