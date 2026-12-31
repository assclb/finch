package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type preToolUseInput struct {
	ToolCall struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
	CWD string `json:"cwd"`
}

type preToolUseOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

type hookPolicy struct {
	allowedReadRoots []string
	playbookScripts  []string
}

func defaultHookPolicy(cfg Config) hookPolicy {
	var roots []string
	addRoot := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if info, err := os.Stat(p); err == nil && info.IsDir() && !slices.Contains(roots, p) {
			roots = append(roots, p)
		}
	}

	home, _ := os.UserHomeDir()
	addRoot(cfg.PlaybookDir)
	if home != "" {
		addRoot(filepath.Join(home, ".agents", "skills", "tanyu-playbook"))
		addRoot(filepath.Join(home, ".agents", "skills", "tanyu-client-playbook"))
	}
	if cfg.WorkspaceDir != "" {
		addRoot(filepath.Join(cfg.WorkspaceDir, "playbook"))
		addRoot(filepath.Join(cfg.WorkspaceDir, "docs"))
		if cfg.AllowRepoRead {
			addRoot(filepath.Join(cfg.WorkspaceDir, "repos", "development"))
			addRoot(filepath.Join(cfg.WorkspaceDir, "repos", "references"))
		}
	}
	// Allow reading downloaded ATM ticket screenshots under $TMPDIR/tanyu-tickets only.
	ticketShotsDir := filepath.Join(os.TempDir(), "tanyu-tickets")
	if resolved, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		ticketShotsDir = filepath.Join(resolved, "tanyu-tickets")
	}
	if !slices.Contains(roots, ticketShotsDir) {
		roots = append(roots, ticketShotsDir)
	}
	for _, extra := range cfg.ExtraReadDirs {
		addRoot(extra)
	}

	var scripts []string
	for _, r := range roots {
		if _, err := os.Stat(filepath.Join(r, "pb.cjs")); err == nil {
			scripts = append(scripts, r)
		}
	}
	return hookPolicy{allowedReadRoots: roots, playbookScripts: scripts}
}

// RunGuardHook reads an agy PreToolUse JSON payload from stdin and writes an
// explicit allow/deny decision to stdout. Unknown tools and any write/delete/
// shell-injection/secret-path attempts are denied fail-closed.
func RunGuardHook(cfgPath string, in io.Reader, out io.Writer) int {
	cfg, _, err := LoadOrInitConfig(cfgPath)
	if err != nil {
		writeHookDecision(out, "deny", "无法加载值守配置，默认拒绝工具调用")
		return 0
	}
	raw, err := io.ReadAll(io.LimitReader(in, 256*1024))
	if err != nil {
		writeHookDecision(out, "deny", "读取工具请求失败")
		return 0
	}
	var req preToolUseInput
	if err := json.Unmarshal(raw, &req); err != nil {
		writeHookDecision(out, "deny", "工具请求格式无效")
		return 0
	}
	policy := defaultHookPolicy(cfg)
	decision, reason := policy.Evaluate(req.ToolCall.Name, req.ToolCall.Args, req.CWD)
	writeHookDecision(out, decision, reason)
	return 0
}

func writeHookDecision(out io.Writer, decision, reason string) {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(preToolUseOutput{Decision: decision, Reason: reason})
}

var (
	shellMetaPattern   = regexp.MustCompile(`[;&|` + "`" + `<>\r\n]|\$\(|\$\{`)
	sensitivePathTerms = []string{
		"/.local/", "/.local", "/.env", "/.ssh", "/.aws", "/.kube", "/.gnupg",
		"/.gemini", "/.codex", "/.paseo", "/.easytier", "/.git/config",
		"credentials", "oauth-token", "keychain", "id_rsa", "id_ed25519",
		".pem", ".key", ".p12", ".pfx", "bot.json", "cookies", "secret",
		"/library/application support/", "/etc/", "/private/etc/", "/var/db/", "/var/root/",
	}
)

var allowedPBCommands = map[string]bool{
	"trace":     true,
	"tls":       true,
	"prom":      true,
	"k8s":       true,
	"cloud":     true,
	"compass":   true,
	"preflight": true,
	"gitlab":    true,
	"help":      true,
}

var allowedTicketSubcmds = map[string]bool{
	"show":          true,
	"inspect":       true,
	"list":          true,
	"me":            true,
	"members":       true,
	"patrol":        true,
	"notifications": true,
}

var allowedFeijianSubcmds = map[string]bool{
	"status":   true,
	"context":  true,
	"chats":    true,
	"messages": true,
	"thread":   true,
	"search":   true,
	"inspect":  true,
	"people":   true,
	"docs":     true,
	"wiki":     true,
}

var dangerousArgTokens = []string{
	"--export-bundle", "--screenshots-dir", "--allow-profile-read",
	"--force", "--dry-run", "apply", "delete", "patch", "scale",
	"rollout", "exec", "edit", "create", "replace", "drain", "cordon",
	"claim", "release", "transfer", "assign", "comment", "complete", "close",
	"sync-browser", "set-ticket-auth", "init", "set", "update", "submit",
}

func (p hookPolicy) Evaluate(toolName string, args map[string]any, cwd string) (string, string) {
	name := strings.ToLower(strings.TrimSpace(toolName))
	switch name {
	case "read_file", "view_file", "view_file_outline", "view_code_item",
		"list_dir", "find_by_name", "grep_search", "glob", "search_files":
		return p.evaluateReadTool(args, cwd)
	case "run_command", "bash", "shell", "execute_command":
		cmd := extractStringArg(args, "CommandLine", "command", "cmd")
		return p.evaluateCommand(cmd)
	default:
		return "deny", "只读值守模式禁止调用写操作或其他未授权工具：" + toolName
	}
}

func (p hookPolicy) evaluateReadTool(args map[string]any, cwd string) (string, string) {
	target := extractStringArg(args,
		"Path", "path", "AbsolutePath", "FilePath", "file_path",
		"DirectoryPath", "SearchPath", "SearchDirectory", "dir", "root",
	)
	if target == "" {
		return "deny", "只读工具必须显式提供白名单路径"
	}
	if !filepath.IsAbs(target) && cwd != "" {
		target = filepath.Join(cwd, target)
	}
	if !p.isAllowedReadPath(target) {
		return "deny", "路径不在只读白名单目录或命中敏感路径拦截：" + target
	}
	return "allow", "白名单只读路径放行"
}

func (p hookPolicy) isAllowedReadPath(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	clean := filepath.Clean(raw)
	if isSensitivePath(clean) {
		return false
	}
	resolved := clean
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		resolved = eval
		if isSensitivePath(resolved) {
			return false
		}
	}
	for _, root := range p.allowedReadRoots {
		if pathWithinRoot(resolved, root) {
			return true
		}
	}
	return false
}

func isSensitivePath(p string) bool {
	norm := strings.ToLower(filepath.ToSlash(p))
	for _, term := range sensitivePathTerms {
		if strings.Contains(norm, term) {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(p))
	if strings.HasPrefix(base, ".env") || strings.Contains(base, "cookie") || strings.Contains(base, "secret") || strings.Contains(base, "token") {
		return true
	}
	return false
}

func pathWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (p hookPolicy) evaluateCommand(cmdLine string) (string, string) {
	cmdLine = strings.TrimSpace(cmdLine)
	if cmdLine == "" {
		return "deny", "空命令拒绝执行"
	}
	if shellMetaPattern.MatchString(cmdLine) {
		return "deny", "禁止管道、重定向、命令串联或子命令替换"
	}
	tokens, ok := splitSimpleArgs(cmdLine)
	if !ok || len(tokens) == 0 {
		return "deny", "命令参数解析失败，拒绝执行"
	}
	// Allow a single safe PATH prefix if needed? No — require direct executable
	// to keep parsing unambiguous and injection-proof.
	exe := filepath.Base(tokens[0])
	switch exe {
	case "node":
		return p.evaluateNodePlaybook(tokens[1:])
	case "feijian":
		return p.evaluateFeijianCLI(tokens[1:])
	default:
		return "deny", "只读值守仅放行白名单 Playbook 只读查询脚本与 feijian 只读查询，拒绝：" + exe
	}
}

func (p hookPolicy) evaluateNodePlaybook(args []string) (string, string) {
	if len(args) < 2 {
		return "deny", "node 命令缺少白名单脚本与只读子命令"
	}
	scriptPath := args[0]
	if !p.isAllowedPlaybookScript(scriptPath) {
		return "deny", "仅允许执行白名单 Playbook 脚本：" + scriptPath
	}
	scriptBase := filepath.Base(scriptPath)
	sub := strings.ToLower(args[1])
	rest := args[2:]

	if hasDangerousArgs(rest) {
		return "deny", "命令包含被禁止的写/导出参数"
	}

	switch scriptBase {
	case "pb.cjs":
		if sub == "ticket" {
			if len(rest) == 0 || !allowedTicketSubcmds[strings.ToLower(rest[0])] {
				return "deny", "工单工具仅允许只读查询（show/inspect/list/me/members/patrol/notifications）"
			}
			if hasDangerousArgs(rest[1:]) {
				return "deny", "工单查询禁止写盘或流转参数"
			}
			return "allow", "放行 Playbook 工单只读查询"
		}
		if sub == "aipaas" {
			if len(rest) > 0 && slices.Contains([]string{"login", "sync", "set", "auth"}, strings.ToLower(rest[0])) {
				return "deny", "aipaas 仅允许只读查询"
			}
			return "allow", "放行 Playbook AIPAAS 只读查询"
		}
		if sub == "doctor" {
			if len(rest) > 0 && slices.Contains([]string{"state", "--for", "--fast", "--json", "--offline"}, strings.ToLower(rest[0])) {
				return "allow", "放行 Playbook 只读状态检查"
			}
			return "deny", "doctor 仅允许只读 state 检查"
		}
		if allowedPBCommands[sub] {
			return "allow", "放行 Playbook 只读观测命令：" + sub
		}
		return "deny", "pb.cjs 子命令不在只读白名单中：" + sub
	case "ticket.cjs":
		if !allowedTicketSubcmds[sub] {
			return "deny", "ticket.cjs 仅允许只读子命令"
		}
		return "allow", "放行 ticket.cjs 只读查询"
	case "tls.cjs", "prom.cjs", "k8s.cjs", "gitlab.cjs", "aipaas.cjs":
		return "allow", "放行 Playbook 只读观测脚本：" + scriptBase
	default:
		return "deny", "脚本不在只读执行白名单中：" + scriptBase
	}
}

func (p hookPolicy) isAllowedPlaybookScript(scriptPath string) bool {
	if isSensitivePath(scriptPath) {
		return false
	}
	resolved := filepath.Clean(scriptPath)
	if eval, err := filepath.EvalSymlinks(resolved); err == nil {
		resolved = eval
	}
	for _, root := range p.playbookScripts {
		if pathWithinRoot(resolved, root) {
			return true
		}
	}
	return false
}

func (p hookPolicy) evaluateFeijianCLI(args []string) (string, string) {
	if len(args) == 0 {
		return "deny", "feijian 缺少只读子命令"
	}
	sub := strings.ToLower(args[0])
	if !allowedFeijianSubcmds[sub] {
		return "deny", "feijian 仅放行只读查询命令，拒绝：" + sub
	}
	return "allow", "放行 feijian 只读查询"
}

func hasDangerousArgs(args []string) bool {
	for _, a := range args {
		low := strings.ToLower(strings.TrimSpace(a))
		for _, bad := range dangerousArgTokens {
			if low == bad || strings.HasPrefix(low, bad+"=") {
				return true
			}
		}
		if isSensitivePath(a) {
			return true
		}
	}
	return false
}

func extractStringArg(args map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := args[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// splitSimpleArgs splits a shell-free command line supporting single and double quotes.
func splitSimpleArgs(s string) ([]string, bool) {
	var out []string
	var cur strings.Builder
	inSingle, inDouble := false, false
	hasToken := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case inSingle:
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
		case inDouble:
			if ch == '"' {
				inDouble = false
			} else if ch == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(ch)
			}
		case ch == '\'':
			inSingle = true
			hasToken = true
		case ch == '"':
			inDouble = true
			hasToken = true
		case ch == ' ' || ch == '\t':
			if hasToken {
				out = append(out, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteByte(ch)
			hasToken = true
		}
	}
	if inSingle || inDouble {
		return nil, false
	}
	if hasToken {
		out = append(out, cur.String())
	}
	return out, true
}
