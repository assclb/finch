package desktop

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestAttachmentLibrary(t *testing.T) {
	a, tt := screen(t)
	a.choose("notes")
	tt.SetSize(730, 520)
	a.prefs.Dark = true
	tt.Frame()
	click(t, tt, "会话附件")
	if len(a.pane.files) != 1 || a.pane.files[0].Attachment.Key != "cover" || !tt.HasText("夏日海岸.png") {
		t.Fatal("missing embedded photo")
	}
	click(t, tt, "文件")
	if !tt.HasText("暂无匹配的附件") {
		t.Fatal("photo shown as file")
	}
	click(t, tt, "图片")
	click(t, tt, "筛选列表")
	tt.Type("导出参数")
	tt.Frame()
	if !tt.HasText("夏日海岸.png") {
		t.Fatal("original text query")
	}
	snapshot(t, tt, "library-dark")
	click(t, tt, "查看附件 rich-demo")
	mediaIdle(t, a, tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "查看来源 rich-demo")
	tt.Frame()
	if a.pane.name != "" || a.chat.focused != "rich-demo" {
		t.Fatal("jump", a.pane.name, a.chat.focused)
	}
}
