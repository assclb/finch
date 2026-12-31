package trigger

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"finch/internal/localapi"
)

func boolPtr(v bool) *bool { return &v }

func TestEvaluateRuleAndTemplateRendering(t *testing.T) {
	rule := Rule{
		ID:      "bot-push",
		Name:    "机器人推送路由",
		Enabled: true,
		When: Match{
			ChatIDs:     []string{"chat-bot-1"},
			IsDirect:    boolPtr(true),
			SenderIsBot: boolPtr(true),
			MsgTypes:    []int{14},
			Contains:    "工单指派",
			Regex:       `工单\s*#(\d+)`,
		},
		Guard: Guard{
			DedupKey: "ticket-{{match.1}}",
		},
		Do: Action{
			Type: "exec",
			Cmd:  []string{"relay", "thread", "create", "--prompt", "来源:{{chat_name}} 单号:{{match.1}} 链接:{{links.0}} 正文:{{content}}"},
		},
	}

	ev := localapi.Event{
		Type:        "message",
		Mode:        "live",
		ChatID:      "chat-bot-1",
		ChatName:    "通知助手",
		IsDirect:    true,
		MsgID:       "m-100",
		MsgType:     14,
		SenderID:    "bot-9",
		SenderName:  "通知助手",
		SenderIsBot: true,
		Content:     "工单指派\n张三 将工单 #626 指派给你",
		Links:       []string{"https://example.com/tickets/626"},
	}

	res := EvaluateRule(rule, ev, false)
	if !res.Matched {
		t.Fatalf("expected match, got reason=%q", res.Reason)
	}
	if res.DedupKey != "bot-push:ticket-626" {
		t.Fatalf("unexpected dedup key: %q", res.DedupKey)
	}
	wantPrompt := "来源:通知助手 单号:626 链接:https://example.com/tickets/626 正文:工单指派\n张三 将工单 #626 指派给你"
	if res.RenderedCmd[4] != wantPrompt {
		t.Fatalf("rendered prompt = %q, want %q", res.RenderedCmd[4], wantPrompt)
	}

	// Gate-protected rule blocks when gate is closed.
	rule.Guard.RequireGate = true
	if r := EvaluateRule(rule, ev, false); r.Matched {
		t.Fatal("expected gate-protected rule to skip when gate is closed")
	}
	if r := EvaluateRule(rule, ev, true); !r.Matched {
		t.Fatalf("expected gate-protected rule to match when gate is open, got %q", r.Reason)
	}

	// Group @me filter check.
	groupRule := Rule{
		ID:      "grp",
		Name:    "群艾特",
		Enabled: true,
		When:    Match{IsDirect: boolPtr(false), AtMe: true},
		Do:      Action{Type: "webhook", URL: "https://example.com/hook"},
	}
	if r := EvaluateRule(groupRule, ev, false); r.Matched {
		t.Fatal("direct event must not match group rule")
	}
	evGroup := localapi.Event{Type: "message", Mode: "live", ChatID: "g1", IsDirect: false, AtMe: true, Content: "@我 看下"}
	if r := EvaluateRule(groupRule, evGroup, false); !r.Matched {
		t.Fatalf("expected group @me match, got %q", r.Reason)
	}
}

func TestCommandLineRoundTrip(t *testing.T) {
	in := `relay thread create --bot 123 --prompt "第一行\n第二行 \"测试\"" --tag 'a b'`
	args, err := ParseCommandLine(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"relay", "thread", "create", "--bot", "123", "--prompt", "第一行\n第二行 \"测试\"", "--tag", "a b"}
	if !slices.Equal(args, want) {
		t.Fatalf("parsed=%#v want=%#v", args, want)
	}
	formatted := FormatCommandLine(args)
	again, err := ParseCommandLine(formatted)
	if err != nil || !slices.Equal(again, want) {
		t.Fatalf("roundtrip=%#v err=%v", again, err)
	}
	if _, err := ParseCommandLine(`relay "unclosed`); err == nil {
		t.Fatal("expected error for unclosed quote")
	}
}

func TestRunnerExecDeduplicationAndWebhook(t *testing.T) {
	dir := t.TempDir()
	var webhookHits atomic.Int32
	var mu sync.Mutex
	var receivedEvent localapi.Event
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			RuleID string         `json:"rule_id"`
			Event  localapi.Event `json:"event"`
		}
		if json.Unmarshal(body, &payload) == nil {
			mu.Lock()
			receivedEvent = payload.Event
			mu.Unlock()
		}
		webhookHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("accepted"))
	}))
	defer srv.Close()

	outFile := filepath.Join(dir, "stdin.json")
	cfg := Config{
		Enabled: true,
		Rules: []Rule{
			{
				ID:      "r-exec",
				Name:    "写 stdin 到文件",
				Enabled: true,
				When:    Match{ChatIDs: []string{"c1"}, Regex: `#(\d+)`},
				Guard:   Guard{DedupKey: "k-{{match.1}}", DedupTTLSec: 60},
				Do: Action{
					Type: "exec",
					Cmd:  []string{"/bin/sh", "-c", "cat > " + outFile},
				},
			},
			{
				ID:      "r-hook",
				Name:    "回调测试",
				Enabled: true,
				When:    Match{ChatIDs: []string{"c1"}},
				Do:      Action{Type: "webhook", URL: srv.URL},
			},
		},
	}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	runner := NewRunner(dir, nil)
	ev1 := localapi.Event{Type: "message", Mode: "live", ChatID: "c1", MsgID: "m1", Content: "新任务 #888"}
	ev2 := localapi.Event{Type: "message", Mode: "live", ChatID: "c1", MsgID: "m2", Content: "重复通知 #888"}
	runner.Dispatch(ev1, false)
	runner.Dispatch(ev2, false)
	runner.Wait()
	runner.Close()

	// r-exec deduped by k-888 (ran once), r-hook deduped by msg_id (ran twice).
	if webhookHits.Load() != 2 || receivedEvent.ChatID != "c1" {
		t.Fatalf("expected 2 webhook deliveries, got %d", webhookHits.Load())
	}
	raw, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"msg_id":"m1"`) {
		t.Fatalf("expected exec stdin JSON with m1, got %s", string(raw))
	}
	logs := ReadLogs(dir, 10)
	if len(logs) != 3 {
		t.Fatalf("expected 3 persisted logs (1 exec + 2 webhook), got %d: %+v", len(logs), logs)
	}
	for _, l := range logs {
		if !l.OK {
			t.Fatalf("unexpected failed log: %+v", l)
		}
	}

	// Ensure Execute respects context cancellation cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	entry := Execute(ctx, cfg.Rules[1], EvaluateRule(cfg.Rules[1], ev1, false), ev1)
	if !entry.OK || entry.Output != "accepted" {
		t.Fatalf("direct webhook execute failed: %+v", entry)
	}
}
