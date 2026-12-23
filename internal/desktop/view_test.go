package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

func screen(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a, err := NewPreview(db, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return a, ui.NewTester(a.View, 1050, 730)
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestLayout(t *testing.T) {
	_, tt := screen(t)
	for _, size := range []struct {
		w, h int
		name string
	}{{1050, 730, "chat"}, {730, 520, "small"}} {
		tt.SetSize(size.w, size.h)
		tt.Advance(time.Second)
		tt.Frame()
		snapshot(t, tt, size.name)
		if rect, ok := tt.Find(AppName); !ok || rect.X < 76 || !tt.HasText("飞简") {
			t.Errorf("brand missing or overlaps window buttons at %dx%d: %+v", size.w, size.h, rect)
		}
		for _, label := range []string{"输入消息", "发送", "搜索会话", "离线预览"} {
			rect, ok := tt.Find(label)
			if !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(size.w)+1 || rect.Y+rect.H > float32(size.h)+1 {
				t.Errorf("%s at %dx%d: %+v", label, size.w, size.h, rect)
			}
		}
	}
}

func TestDarkPreferences(t *testing.T) {
	a, tt := screen(t)
	defer a.CloseMedia()
	click(t, tt, "偏好设置")
	click(t, tt, "开启深色外观")
	tt.Advance(time.Second)
	tt.Frame()
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "关闭深色外观"); !ok || !sw.Checked || !a.prefs.Dark {
		t.Fatal("expected a dark-mode switch instead of a text button")
	}
	click(t, tt, "开启紧凑消息间距")
	if !a.prefs.Compact || !a.prefs.Dark {
		t.Fatal("dark preferences changed the wrong option")
	}
	click(t, tt, "关闭深色外观")
	tt.Frame()
	if a.prefs.Dark || !tt.HasText("开启深色外观") || !a.prefs.Compact {
		t.Fatal("light appearance or current preferences not restored")
	}
}

func TestDraftAndSend(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "输入消息")
	tt.Type("我再看一下")
	click(t, tt, "陆扬")
	if a.active != "yang" || a.people["yang"].draft != "" || !tt.HasText("我再看一下") {
		t.Fatalf("draft leaked: %s %q", a.active, a.people["studio"].draft)
	}
	click(t, tt, "产品设计组")
	click(t, tt, "输入消息")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if a.people["studio"].draft != "" || a.chat.messages[len(a.chat.messages)-1].Content != "我再看一下" {
		t.Fatalf("send failed %q", a.people["studio"].draft)
	}
}

func TestFindAndFilter(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "未读")
	if len(a.visible()) != 4 {
		t.Fatal("unread")
	}
	click(t, tt, "林小满")
	if a.active != "lin" || len(a.visible()) != 3 {
		t.Fatal("read")
	}
	click(t, tt, "全部")
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("研发")
	if len(a.visible()) != 1 {
		t.Fatal(a.sidebar.query)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.active != "release" {
		t.Fatal(a.active)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("不存在")
	tt.Frame()
	if !tt.HasText("没有找到相关消息") {
		t.Fatal(a.chat.find)
	}
	tt.Key(0, ui.KeyEscape)
	if a.chat.searching {
		t.Fatal("find still open")
	}
}

func TestPicture(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "放大封面 1")
	if a.preview != 1 {
		t.Fatal("preview")
	}
	tt.Key(0, ui.KeyRight)
	if a.preview != 2 {
		t.Fatal("next")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.preview != 0 || !tt.HasText("输入消息") {
		t.Fatal("close")
	}
}

func TestComposerActions(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "提及成员")
	click(t, tt, "@林小满")
	if a.people["studio"].draft != "@林小满 " {
		t.Fatal(a.people["studio"].draft)
	}
	click(t, tt, "表情")
	click(t, tt, "👍")
	if a.people["studio"].draft != "@林小满 👍" {
		t.Fatal(a.people["studio"].draft)
	}
	click(t, tt, "发送")
	if a.chat.messages[len(a.chat.messages)-1].Content != "@林小满 👍" {
		t.Fatal("message not appended")
	}
	click(t, tt, "取消置顶")
	if a.people["studio"].pinned {
		t.Fatal("expected unpinned")
	}
	click(t, tt, "置顶会话")
	if !a.people["studio"].pinned {
		t.Fatal("expected pinned")
	}
}

func snapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("FINCH_PREVIEW_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
