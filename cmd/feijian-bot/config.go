package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	EngineGeminiNeon    = "gemini-neon"
	EngineGPT63Astra    = "gpt-6.3-astra"
	defaultAgyModel     = "gemini-4-neon-medium"
	defaultPlaybookPath = ".agents/skills/tanyu-playbook"
	defaultTicketPath   = ".agents/skills/tanyu-playbook/scripts/ticket.cjs"
)

type Whitelist struct {
	Chats []string `json:"chats"`
	Users []string `json:"users"`
}

type Config struct {
	Engine           string    `json:"engine"`
	AgyModel         string    `json:"agy_model,omitempty"`
	CodexModel       string    `json:"codex_model,omitempty"`
	MaxConcurrency   int       `json:"max_concurrency"`
	MaxQueue         int       `json:"max_queue"`
	CooldownSec      int       `json:"cooldown_sec"`
	ContextMessages  int       `json:"context_messages"`
	TimeoutSec       int       `json:"timeout_sec"`
	MaxReplyChars    int       `json:"max_reply_chars"`
	ProcessingEmoji  string    `json:"processing_emoji,omitempty"`
	DoneEmoji        string    `json:"done_emoji,omitempty"`
	AllowTicketQuery bool      `json:"allow_ticket_query"`
	AllowPlaybook    bool      `json:"allow_playbook"`
	AllowRepoRead    bool      `json:"allow_repo_read"`
	PlaybookDir      string    `json:"playbook_dir,omitempty"`
	WorkspaceDir     string    `json:"workspace_dir,omitempty"`
	ExtraReadDirs    []string  `json:"extra_read_dirs,omitempty"`
	TicketScript     string    `json:"ticket_script,omitempty"`
	Whitelist        Whitelist `json:"whitelist"`
}

func DefaultConfig() Config {
	playbookDir := ""
	ticketScript := ""
	workspaceDir := ""
	if home, err := os.UserHomeDir(); err == nil {
		pb := filepath.Join(home, defaultPlaybookPath)
		if info, err := os.Stat(pb); err == nil && info.IsDir() {
			playbookDir = pb
			if resolved, err := filepath.EvalSymlinks(pb); err == nil {
				parent := filepath.Dir(resolved)
				if _, err := os.Stat(filepath.Join(parent, "playbook")); err == nil {
					workspaceDir = parent
				}
			}
		}
		cand := filepath.Join(home, defaultTicketPath)
		if _, err := os.Stat(cand); err == nil {
			ticketScript = cand
		}
	}
	return Config{
		Engine:           EngineGeminiNeon,
		AgyModel:         defaultAgyModel,
		MaxConcurrency:   5,
		MaxQueue:         25,
		CooldownSec:      10,
		ContextMessages:  15,
		TimeoutSec:       600,
		MaxReplyChars:    1200,
		ProcessingEmoji:  "OnIt",
		DoneEmoji:        "DONE",
		AllowTicketQuery: true,
		AllowPlaybook:    true,
		AllowRepoRead:    true,
		PlaybookDir:      playbookDir,
		WorkspaceDir:     workspaceDir,
		TicketScript:     ticketScript,
		Whitelist: Whitelist{
			Chats: []string{},
			Users: []string{},
		},
	}
}

func NormalizeEngine(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "gemini-neon", "gemini", "neon", "agy":
		return EngineGeminiNeon
	case "gpt-6.3-astra", "chatgpt-6.3-astra", "astra", "codex", "gpt":
		return EngineGPT63Astra
	default:
		return strings.TrimSpace(raw)
	}
}

func EngineDisplayName(engine string) string {
	switch NormalizeEngine(engine) {
	case EngineGPT63Astra:
		return "ChatGPT 6.3 Astra"
	default:
		return "Gemini Neon"
	}
}

func EngineSignature(engine string) string {
	return "— 本次消息来自 " + EngineDisplayName(engine)
}

func (c *Config) normalize() error {
	c.Engine = NormalizeEngine(c.Engine)
	if c.Engine != EngineGeminiNeon && c.Engine != EngineGPT63Astra {
		return fmt.Errorf("不支持的 engine %q，可选 %s 或 %s", c.Engine, EngineGeminiNeon, EngineGPT63Astra)
	}
	if strings.TrimSpace(c.AgyModel) == "" {
		c.AgyModel = defaultAgyModel
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = 5
	}
	if c.MaxConcurrency > 16 {
		c.MaxConcurrency = 16
	}
	if c.MaxQueue <= 0 {
		c.MaxQueue = 25
	}
	if c.CooldownSec < 0 {
		c.CooldownSec = 0
	}
	if c.ContextMessages <= 0 {
		c.ContextMessages = 15
	}
	if c.ContextMessages > 40 {
		c.ContextMessages = 40
	}
	if c.TimeoutSec <= 0 {
		c.TimeoutSec = 600
	}
	if c.MaxReplyChars <= 0 {
		c.MaxReplyChars = 1200
	}
	if strings.TrimSpace(c.ProcessingEmoji) == "" {
		c.ProcessingEmoji = "OnIt"
	}
	if strings.TrimSpace(c.DoneEmoji) == "" {
		c.DoneEmoji = "DONE"
	}
	if strings.TrimSpace(c.PlaybookDir) == "" {
		if home, err := os.UserHomeDir(); err == nil {
			pb := filepath.Join(home, defaultPlaybookPath)
			if info, err := os.Stat(pb); err == nil && info.IsDir() {
				c.PlaybookDir = pb
			}
		}
	}
	if strings.TrimSpace(c.WorkspaceDir) == "" && strings.TrimSpace(c.PlaybookDir) != "" {
		if resolved, err := filepath.EvalSymlinks(c.PlaybookDir); err == nil {
			parent := filepath.Dir(resolved)
			if _, err := os.Stat(filepath.Join(parent, "playbook")); err == nil {
				c.WorkspaceDir = parent
			}
		}
	}
	if c.AllowTicketQuery && strings.TrimSpace(c.TicketScript) == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cand := filepath.Join(home, defaultTicketPath)
			if _, err := os.Stat(cand); err == nil {
				c.TicketScript = cand
			}
		}
	}
	return nil
}

func LoadOrInitConfig(path string) (Config, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg := DefaultConfig()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return cfg, false, err
		}
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return cfg, false, err
		}
		raw = append(raw, '\n')
		if err := os.WriteFile(path, raw, 0600); err != nil {
			return cfg, false, err
		}
		return cfg, true, nil
	}
	if err != nil {
		return Config{}, false, err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	if err := cfg.normalize(); err != nil {
		return Config{}, false, err
	}
	return cfg, false, nil
}
