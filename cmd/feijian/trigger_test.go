package main

import (
	"encoding/json"
	"slices"
	"testing"

	"finch/internal/trigger"
)

func TestTriggerCLILifecycle(t *testing.T) {
	root := t.TempDir()

	// Add rule with --exec containing downstream flags (--host, --bot, --prompt).
	rep, code := runTriggerCommand(root, []string{
		"trigger", "add",
		"--id", "ticket-assign",
		"--name", "工单指派路由",
		"--chat", "7725296198369692624",
		"--contains", "工单指派",
		"--regex", `工单\s*#(\d+)`,
		"--dedup", "ticket-{{match.1}}",
		"--exec", "relay", "thread", "create", "--host", "local", "--bot", "abc", "--prompt", "处理 {{content}}",
	})
	if code != 0 || !rep.OK {
		t.Fatalf("add failed: code=%d rep=%+v", code, rep)
	}

	cfg, err := trigger.Load(root)
	if err != nil || len(cfg.Rules) != 1 {
		t.Fatalf("load failed: err=%v rules=%+v", err, cfg.Rules)
	}
	wantCmd := []string{"relay", "thread", "create", "--host", "local", "--bot", "abc", "--prompt", "处理 {{content}}"}
	if !slices.Equal(cfg.Rules[0].Do.Cmd, wantCmd) {
		t.Fatalf("cmd=%#v want=%#v", cfg.Rules[0].Do.Cmd, wantCmd)
	}

	// List returns the rule.
	rep, code = runTriggerCommand(root, []string{"trigger", "list"})
	if code != 0 || !rep.OK {
		t.Fatalf("list failed: %+v", rep)
	}
	raw, _ := json.Marshal(rep.Data)
	if len(raw) == 0 {
		t.Fatal("empty list response")
	}

	// Dry-run mock test against the rule.
	rep, code = runTriggerCommand(root, []string{
		"trigger", "test", "ticket-assign",
		"--chat", "7725296198369692624",
		"--chat-name", "工单助手",
		"--mock-direct", "--mock-bot",
		"--mock-text", "工单指派\n张三 将工单 #626 指派给你",
	})
	if code != 0 || !rep.OK {
		t.Fatalf("mock test failed: code=%d rep=%+v", code, rep)
	}
	dataMap, _ := rep.Data.(map[string]any)
	evalRes, _ := dataMap["eval"].(trigger.EvalResult)
	if !evalRes.Matched || evalRes.DedupKey != "ticket-assign:ticket-626" {
		t.Fatalf("unexpected mock eval: %+v", evalRes)
	}

	// Disable -> Enable -> Global off -> Delete.
	if rep, code = runTriggerCommand(root, []string{"trigger", "disable", "ticket-assign"}); code != 0 || !rep.OK {
		t.Fatalf("disable failed: %+v", rep)
	}
	cfg, _ = trigger.Load(root)
	if cfg.Rules[0].Enabled {
		t.Fatal("expected disabled")
	}
	if rep, code = runTriggerCommand(root, []string{"trigger", "enable", "ticket-assign"}); code != 0 || !rep.OK {
		t.Fatalf("enable failed: %+v", rep)
	}
	if rep, code = runTriggerCommand(root, []string{"trigger", "off"}); code != 0 || !rep.OK {
		t.Fatalf("off failed: %+v", rep)
	}
	cfg, _ = trigger.Load(root)
	if cfg.Enabled {
		t.Fatal("expected global disabled")
	}
	if rep, code = runTriggerCommand(root, []string{"trigger", "rm", "ticket-assign"}); code != 0 || !rep.OK {
		t.Fatalf("rm failed: %+v", rep)
	}
	cfg, _ = trigger.Load(root)
	if len(cfg.Rules) != 0 {
		t.Fatalf("expected 0 rules after rm, got %d", len(cfg.Rules))
	}
}
