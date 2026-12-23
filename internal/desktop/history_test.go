package desktop

import (
	"strings"
	"testing"

	"finch/internal/preview"
	"github.com/egoist/mygo/ui"
)

func TestLongConversation(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "客户端研发")
	if len(a.chat.messages) != 50 || !a.chat.older || a.chat.newer {
		t.Fatalf("initial window %+v", a.chat.messages[0])
	}
	for i := 0; i < 5; i++ {
		tt.Scroll(500, 300, 0, -6000)
		tt.Frame()
		if len(a.chat.messages) > 100 {
			t.Fatalf("unbounded page %d", len(a.chat.messages))
		}
	}
	if a.chat.older || !a.chat.newer || a.chat.messages[0].ID != "sample-0" || !tt.HasText("快捷键的验收稿") {
		t.Fatalf("first=%v last=%v older=%v newer=%v", a.chat.messages[0].ID, a.chat.messages[len(a.chat.messages)-1].ID, a.chat.older, a.chat.newer)
	}
	for i := 0; i < 5; i++ {
		tt.Scroll(500, 300, 0, 6000)
		tt.Frame()
	}
	if a.chat.newer || !tt.HasText("新版打包好了") {
		t.Fatal("lost recent messages")
	}
	tt.Scroll(500, 300, 0, -2500)
	tt.Frame()
	click(t, tt, "回到最新")
	if !tt.HasText("新版打包好了") {
		t.Fatal("jump to latest failed")
	}
}

func TestCrossPageReply(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "客户端研发")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("快捷键的验收稿")
	tt.Frame()
	if len(a.chat.messages) != 1 || a.chat.messages[0].ID != "sample-0" {
		t.Fatalf("search matched %d", len(a.chat.messages))
	}
	tt.Move(420, 150)
	click(t, tt, "引用回复")
	click(t, tt, "输入消息")
	tt.Type("下次一起更新")
	click(t, tt, "产品设计组")
	if a.people["studio"].reply.ID != "" {
		t.Fatal("cross-chat reply")
	}
	click(t, tt, "客户端研发")
	if !tt.HasText("取消引用") {
		t.Fatal("lost quote")
	}
	snapshot(t, tt, "reply")
	click(t, tt, "发送")
	sent := a.chat.messages[len(a.chat.messages)-1]
	if sent.Parent != "sample-0" || sent.Content != "下次一起更新" || a.people["release"].reply.ID != "" {
		t.Fatal(sent)
	}
	click(t, tt, "定位原消息 "+sent.ID)
	if a.chat.focused != "sample-0" || !tt.HasText("快捷键的验收稿") {
		t.Fatalf("misdirected jump %s", a.chat.focused)
	}
	click(t, tt, "回到最新")
	if !tt.HasText("下次一起更新") {
		t.Fatal("reply lost")
	}
}

func TestSearchContextAndCancel(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "客户端研发")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("离线缓存的回归用例")
	tt.Frame()
	click(t, tt, "查看上下文")
	snapshot(t, tt, "context")
	if a.chat.searching || a.chat.focused != "sample-87" || !tt.HasText("离线缓存的回归用例") {
		t.Fatal(a.chat.focused)
	}
	click(t, tt, "产品设计组")
	tt.Move(440, 150)
	click(t, tt, "引用回复")
	if !strings.Contains(a.people["studio"].reply.Content, "季节封面") {
		t.Fatal(a.people["studio"].reply)
	}
	click(t, tt, "取消引用")
	if a.people["studio"].reply.ID != "" {
		t.Fatal("cancel failed")
	}
}

func TestRecallPreview(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "输入消息")
	tt.Type("本地撤回验证")
	click(t, tt, "发送")
	m := a.chat.messages[len(a.chat.messages)-1]
	if m.ClientID == "" || m.From != preview.SelfID {
		t.Fatal("missing decoded push", m)
	}
	a.people[a.active].reply = m
	tt.Frame()
	if _, ok := tt.Find("撤回消息"); ok {
		t.Fatal("recall must not be a one-click hover action")
	}
	r, ok := tt.Find("更多操作 " + m.ID)
	if !ok {
		t.Fatal("no message menu")
	}
	tt.Move(r.X+12, r.Y+12)
	tt.Frame()
	click(t, tt, "更多操作 "+m.ID)
	if err := tt.ChooseMenuItem("撤回"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	if !a.chat.messages[len(a.chat.messages)-1].Removed || tt.HasText("本地撤回验证") || !tt.HasText("[消息已撤回]") || a.people[a.active].reply.ID != "" {
		t.Fatal("recall failed", a.chat.messages[len(a.chat.messages)-1], a.problem, tt.HasText("本地撤回验证"), tt.HasText("[消息已撤回]"), a.people[a.active].reply.ID)
	}
}
