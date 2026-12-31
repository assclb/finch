package desktop

import (
	"slices"
	"testing"

	"finch/internal/trigger"
)

func TestTriggerSettingsCreateToggleAndDelete(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)

	cfg := trigger.DefaultConfig()
	a.LoadTriggers = func() trigger.Config {
		cp := cfg
		cp.Rules = slices.Clone(cfg.Rules)
		return cp
	}
	a.SaveTriggers = func(next trigger.Config) error {
		cfg = next
		cfg.Rules = slices.Clone(next.Rules)
		return nil
	}
	a.TriggerLogs = func(int) []trigger.LogEntry { return nil }

	click(t, tt, "偏好设置")
	tt.Frame()
	tt.Scroll(600, 400, 0, 400)
	tt.Frame()

	click(t, tt, "+ 新建规则")
	tt.Frame()
	a.pane.triggerEd.name = "机器人卡片路由"
	a.pane.triggerEd.chatInput = "7725296198369692624"
	a.pane.triggerEd.contains = "工单指派"
	a.pane.triggerEd.regex = `工单\s*#(\d+)`
	a.pane.triggerEd.cmdLine = `relay thread create --bot 123 --prompt "单号 {{match.1}}"`
	tt.Frame()
	tt.Scroll(600, 400, 0, 400)
	tt.Frame()
	click(t, tt, "保存触发规则")
	tt.Frame()

	if len(cfg.Rules) != 1 || cfg.Rules[0].Name != "机器人卡片路由" || !slices.Equal(cfg.Rules[0].When.ChatIDs, []string{"7725296198369692624"}) {
		t.Fatalf("unexpected saved rule: %+v", cfg.Rules)
	}
	if !slices.Equal(cfg.Rules[0].Do.Cmd, []string{"relay", "thread", "create", "--bot", "123", "--prompt", "单号 {{match.1}}"}) {
		t.Fatalf("unexpected parsed cmd: %#v", cfg.Rules[0].Do.Cmd)
	}

	id := cfg.Rules[0].ID
	click(t, tt, "停用 "+id)
	tt.Frame()
	if cfg.Rules[0].Enabled {
		t.Fatal("expected rule disabled after toggle")
	}

	click(t, tt, "删除触发器 "+id)
	tt.Frame()
	if len(cfg.Rules) != 0 {
		t.Fatalf("expected rule deleted, got %+v", cfg.Rules)
	}
}
