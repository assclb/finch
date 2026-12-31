package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func buildHooksJSON(exePath, cfgPath string, allowPlaybook bool) ([]byte, error) {
	hookCmd := `printf '{"decision":"deny","reason":"feijian-bot readonly QA sandbox forbids all tool execution"}\n'`
	if allowPlaybook && strings.TrimSpace(exePath) != "" && strings.TrimSpace(cfgPath) != "" {
		hookCmd = fmt.Sprintf("%s --guard-hook --config %s", shellQuote(exePath), shellQuote(cfgPath))
	}
	payload := map[string]any{
		"feijian-bot-readonly-guard": map[string]any{
			"PreToolUse": []map[string]any{
				{
					"matcher": ".*",
					"hooks": []map[string]any{
						{
							"type":    "command",
							"command": hookCmd,
							"timeout": 5,
						},
					},
				},
			},
		},
	}
	return json.MarshalIndent(payload, "", "  ")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// PrepareSandboxDir creates an isolated temporary workspace with a PreToolUse
// guard hook. When allow_playbook is enabled, the hook allows only whitelisted
// read-only Playbook/docs/repo reads and read-only pb.cjs/feijian queries,
// while hard-denying all writes, deletes, arbitrary shell commands, and secret paths.
func PrepareSandboxDir(exePath, cfgPath string, allowPlaybook bool) (string, func(), error) {
	dir, err := os.MkdirTemp("", "feijian-bot-sandbox-*")
	if err != nil {
		return "", nil, err
	}
	agentsDir := filepath.Join(dir, ".agents")
	if err := os.MkdirAll(agentsDir, 0700); err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	hooksData, err := buildHooksJSON(exePath, cfgPath, allowPlaybook)
	if err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	hooksData = append(hooksData, '\n')
	if err := os.WriteFile(filepath.Join(agentsDir, "hooks.json"), hooksData, 0600); err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

func RunEngine(ctx context.Context, cfg Config, sandboxDir, prompt string) (string, error) {
	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch NormalizeEngine(cfg.Engine) {
	case EngineGPT63Astra:
		return runCodex(rctx, cfg, sandboxDir, prompt)
	default:
		return runAgy(rctx, cfg, sandboxDir, prompt)
	}
}

func runAgy(ctx context.Context, cfg Config, sandboxDir, prompt string) (string, error) {
	args := []string{
		"--no-server",
		"--disable-slash-commands",
		"--model", cfg.AgyModel,
		"--output-format", "text",
		"--print-timeout", fmt.Sprintf("%ds", cfg.TimeoutSec),
	}
	if !cfg.AllowPlaybook {
		args = append(args, "--sandbox")
	} else {
		if cfg.PlaybookDir != "" {
			if resolved, err := filepath.EvalSymlinks(cfg.PlaybookDir); err == nil {
				args = append(args, "--add-dir", resolved)
			} else {
				args = append(args, "--add-dir", cfg.PlaybookDir)
			}
		}
		if cfg.WorkspaceDir != "" {
			if docsDir := filepath.Join(cfg.WorkspaceDir, "docs"); isExistingDir(docsDir) {
				args = append(args, "--add-dir", docsDir)
			}
		}
	}
	args = append(args, "--print", prompt)

	cmd := exec.CommandContext(ctx, "agy", args...)
	cmd.Dir = sandboxDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("agy 执行失败: %s", truncateRunes(msg, 240))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func runCodex(ctx context.Context, cfg Config, sandboxDir, prompt string) (string, error) {
	outFile, err := os.CreateTemp(sandboxDir, ".codex-out-*")
	if err != nil {
		return "", err
	}
	outPath := outFile.Name()
	outFile.Close()
	defer os.Remove(outPath)

	workDir := sandboxDir
	if cfg.AllowPlaybook && cfg.PlaybookDir != "" {
		if resolved, err := filepath.EvalSymlinks(cfg.PlaybookDir); err == nil && isExistingDir(resolved) {
			workDir = resolved
		} else if isExistingDir(cfg.PlaybookDir) {
			workDir = cfg.PlaybookDir
		}
	}

	args := []string{
		"exec",
		"--sandbox", "read-only",
		"--ephemeral",
		"--ignore-user-config",
		"--ignore-rules",
		"--skip-git-repo-check",
		"-C", workDir,
		"-o", outPath,
	}
	if strings.TrimSpace(cfg.CodexModel) != "" {
		args = append(args, "-m", strings.TrimSpace(cfg.CodexModel))
	}
	args = append(args, "-")

	cmd := exec.CommandContext(ctx, "codex", args...)
	cmd.Dir = workDir
	cmd.Stdin = strings.NewReader(prompt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("codex 执行失败: %s", truncateRunes(msg, 240))
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return "", fmt.Errorf("读取 codex 输出失败: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

func isExistingDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
