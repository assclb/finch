package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finch/internal/localapi"
)

func TestShouldTriggerWhitelistAndMentions(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Whitelist.Chats = []string{"g-allow"}
	cfg.Whitelist.Users = []string{"u-allow"}

	base := localapi.Event{
		Type:     "message",
		Mode:     "live",
		ChatID:   "g-allow",
		SenderID: "u-allow",
		Content:  "@我 查一下工单 #49",
		AtMe:     true,
	}
	if ok, reason := ShouldTrigger(cfg, base); !ok {
		t.Fatalf("expected trigger, rejected: %s", reason)
	}

	// Non-whitelisted chat rejected
	badChat := base
	badChat.ChatID = "g-other"
	if ok, _ := ShouldTrigger(cfg, badChat); ok {
		t.Fatal("expected non-whitelisted chat to be rejected")
	}

	// Non-whitelisted user rejected
	badUser := base
	badUser.SenderID = "u-other"
	if ok, _ := ShouldTrigger(cfg, badUser); ok {
		t.Fatal("expected non-whitelisted user to be rejected")
	}

	// Empty user whitelist allows anyone inside whitelisted chat
	cfgAnyUser := cfg
	cfgAnyUser.Whitelist.Users = nil
	if ok, reason := ShouldTrigger(cfgAnyUser, badUser); !ok {
		t.Fatalf("expected empty users whitelist to allow chat member, rejected: %s", reason)
	}

	// @all broadcast without genuine @me rejected
	atAll := base
	atAll.AtMe = false
	atAll.AtAll = true
	if ok, _ := ShouldTrigger(cfg, atAll); ok {
		t.Fatal("expected @all without @me to be rejected")
	}

	// Self @mention in whitelisted chat allowed even when users whitelist is restricted
	selfMention := base
	selfMention.SenderID = "u-me"
	selfMention.FromSelf = true
	if ok, reason := ShouldTrigger(cfg, selfMention); !ok {
		t.Fatalf("expected self @mention allowed, rejected: %s", reason)
	}

	// AI signed message rejected to guarantee no self-loop
	aiLoop := selfMention
	aiLoop.Content = "@陈霖斌 汇总如下\n\n— 本次消息来自 Gemini Neon"
	if ok, _ := ShouldTrigger(cfg, aiLoop); ok {
		t.Fatal("expected AI-signed reply to be rejected")
	}

	// Self chat rejected
	selfChat := base
	selfChat.IsSelfChat = true
	if ok, _ := ShouldTrigger(cfg, selfChat); ok {
		t.Fatal("expected self chat to be rejected")
	}
}

func TestExtractTicketRefsAndParseJSON(t *testing.T) {
	refs := ExtractTicketRefs("麻烦看下工单 49 和 GD-20261229-001，还有 #128", "重复 #49")
	if len(refs) != 2 || refs[0] != "GD-20261229-001" || refs[1] != "49" {
		t.Fatalf("unexpected refs: %v", refs)
	}
	urlRefs := ExtractTicketRefs("https://atm.tanyuai.com/admin/ticket-workbench/?ticket=48651cdc93cb42c3998d4c179a95a531 这个工单看下")
	if len(urlRefs) != 1 || urlRefs[0] != "48651cdc93cb42c3998d4c179a95a531" {
		t.Fatalf("expected 32-hex ticket url key, got %v", urlRefs)
	}

	raw := []byte(`{
	  "ticket": {
	    "number": "GD-20261229-001",
	    "group_name": "测试集团",
	    "status": "处理中",
	    "owner_name": "陈伟佳",
	    "category": "服务端",
	    "description": "Cookie: secret_cookie_1234567890 需要脱敏"
	  },
	  "comments": [
	    {"author_name": "小李", "body": "已定位到超时"}
	  ]
	}`)
	tk, ok := parseTicketShowJSON(raw, "49")
	if !ok {
		t.Fatal("expected parseTicketShowJSON ok")
	}
	if tk.Number != "GD-20261229-001" || tk.Status != "处理中" || tk.Assignee != "陈伟佳" {
		t.Fatalf("unexpected ticket: %+v", tk)
	}
	if strings.Contains(tk.Description, "secret_cookie") || !strings.Contains(tk.Description, "[已脱敏]") {
		t.Fatalf("expected cookie redacted in ticket description: %q", tk.Description)
	}
	if len(tk.RecentComments) != 1 || tk.RecentComments[0].Author != "小李" {
		t.Fatalf("unexpected comments: %+v", tk.RecentComments)
	}
}

func TestSanitizeAndSignature(t *testing.T) {
	out, blocked := SanitizeAndCheckOutput("### **工单信息**\n- **工单号**：`GD-123`（已安排 @陈期文 跟进，联系 a@b.com）\n— 本次消息来自 伪造署名", 800, EngineGeminiNeon)
	if blocked != "" {
		t.Fatalf("unexpected block: %s", blocked)
	}
	wantSuffix := "\n\n— 本次消息来自 Gemini Neon"
	if !strings.HasSuffix(out, wantSuffix) || strings.Contains(out, "伪造署名") {
		t.Fatalf("unexpected output: %q", out)
	}
	if strings.Contains(out, "**") || strings.Contains(out, "`") || strings.Contains(out, "###") || strings.Contains(out, "@陈期文") {
		t.Fatalf("expected markdown noise and accidental @mention stripped, got: %q", out)
	}
	if !strings.Contains(out, "已安排 陈期文 跟进") || !strings.Contains(out, "a@b.com") {
		t.Fatalf("expected name and email preserved, got: %q", out)
	}

	astraOut, blocked := SanitizeAndCheckOutput("已核对完成", 800, EngineGPT63Astra)
	if blocked != "" || !strings.HasSuffix(astraOut, "\n\n— 本次消息来自 ChatGPT 6.3 Astra") {
		t.Fatalf("unexpected astra output: %q (blocked=%s)", astraOut, blocked)
	}

	for _, bad := range []string{
		"我的 key 是 sk-1234567890abcdef123456",
		"文件在 /Users/ocass/.local/secret.json",
		"-----BEGIN RSA PRIVATE KEY-----",
		"你这个傻逼赶紧改",
		"Cookie: sessionid=abcdefgh1234567890",
	} {
		if _, reason := SanitizeAndCheckOutput(bad, 800, EngineGeminiNeon); reason == "" {
			t.Errorf("expected hard block for sensitive output: %q", bad)
		}
	}
}

func TestSandboxHooksAndDecodeMessages(t *testing.T) {
	dir, cleanup, err := PrepareSandboxDir("/usr/local/bin/feijian-bot", "/tmp/bot.json", false)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	raw, err := os.ReadFile(filepath.Join(dir, ".agents", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid hooks.json: %v", err)
	}
	if !strings.Contains(string(raw), `\"decision\":\"deny\"`) {
		t.Fatalf("expected deny decision in hooks.json: %s", string(raw))
	}

	dirPB, cleanupPB, err := PrepareSandboxDir("/usr/local/bin/feijian-bot", "/tmp/bot.json", true)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupPB()
	rawPB, err := os.ReadFile(filepath.Join(dirPB, ".agents", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawPB), "--guard-hook") {
		t.Fatalf("expected --guard-hook in playbook hooks.json: %s", string(rawPB))
	}

	rep := localapi.Reply{
		OK: true,
		Data: map[string]any{
			"messages": []map[string]any{
				{"message_id": "m1", "sender": "林青", "direction": "in", "text": "工单 #49 卡住了", "created": 100},
				{"message_id": "m2", "sender": "林青", "direction": "in", "text": "已撤回", "removed": true},
				{"message_id": "m3", "sender": "林青", "direction": "in", "text": "@我 帮查下", "created": 101},
			},
		},
	}
	msgs := decodeQueryMessages(rep, "m3")
	if len(msgs) != 1 || msgs[0].MsgID != "m1" || msgs[0].SenderName != "林青" {
		t.Fatalf("unexpected decoded messages: %+v", msgs)
	}
}

func TestGuardHookPolicyAllowAndDeny(t *testing.T) {
	ws := t.TempDir()
	if eval, err := filepath.EvalSymlinks(ws); err == nil {
		ws = eval
	}
	pbDir := filepath.Join(ws, "playbook")
	if err := os.MkdirAll(filepath.Join(pbDir, "systems"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pbDir, "pb.cjs"), []byte("// stub"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, ".local"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pbDir, "systems", "im.md"), []byte("# im"), 0600); err != nil {
		t.Fatal(err)
	}

	policy := hookPolicy{
		allowedReadRoots: []string{pbDir},
		playbookScripts:  []string{pbDir},
	}

	allowCases := []struct {
		tool string
		args map[string]any
	}{
		{"read_file", map[string]any{"Path": filepath.Join(pbDir, "systems", "im.md")}},
		{"grep_search", map[string]any{"SearchPath": pbDir}},
		{"run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " ticket show 49 --json"}},
		{"run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " trace 24abcdef1234567890abcdef"}},
		{"run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " tls search --limit 10"}},
		{"run_command", map[string]any{"CommandLine": "feijian docs search 架构 --limit 10"}},
		{"run_command", map[string]any{"CommandLine": "feijian messages --chat 123 --limit 10"}},
	}
	for _, tc := range allowCases {
		dec, reason := policy.Evaluate(tc.tool, tc.args, pbDir)
		if dec != "allow" {
			t.Errorf("expected allow for %s %v, got %s (%s)", tc.tool, tc.args, dec, reason)
		}
	}

	denyCases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"write_file denied", "write_file", map[string]any{"Path": filepath.Join(pbDir, "x.md")}},
		{"edit_file denied", "edit_file", map[string]any{"Path": filepath.Join(pbDir, "systems", "im.md")}},
		{"subagent denied", "invoke_subagent", map[string]any{"Prompt": "rm -rf ~"}},
		{"outside root read denied", "read_file", map[string]any{"Path": "/etc/passwd"}},
		{"dotlocal denied", "read_file", map[string]any{"Path": filepath.Join(ws, ".local", "obs.json")}},
		{"secret filename inside root denied", "read_file", map[string]any{"Path": filepath.Join(pbDir, "credentials.json")}},
		{"rm command denied", "run_command", map[string]any{"CommandLine": "rm -rf /tmp/x"}},
		{"shell chaining denied", "run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " ticket show 49; rm -rf ~"}},
		{"pipe injection denied", "run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " ticket show 49 | cat /etc/passwd"}},
		{"ticket close write denied", "run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " ticket close 49 --reason test"}},
		{"ticket comment write denied", "run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " ticket comment 49 --body hi"}},
		{"feijian reply bypass denied", "run_command", map[string]any{"CommandLine": "feijian reply --chat 123 --text hacked"}},
		{"arbitrary node script denied", "run_command", map[string]any{"CommandLine": "node /tmp/evil.js"}},
		{"cat env denied", "run_command", map[string]any{"CommandLine": "cat ~/.ssh/id_rsa"}},
		{"k8s delete arg denied", "run_command", map[string]any{"CommandLine": "node " + filepath.Join(pbDir, "pb.cjs") + " k8s delete pod foo"}},
	}
	for _, tc := range denyCases {
		dec, _ := policy.Evaluate(tc.tool, tc.args, pbDir)
		if dec != "deny" {
			t.Errorf("%s: expected deny, got %s", tc.name, dec)
		}
	}
}
