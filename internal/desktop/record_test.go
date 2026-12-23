package desktop

import (
	"finch/internal/im"
	"finch/internal/im/protocol"
	"testing"
)

func TestRecordDetails(t *testing.T) {
	a, tt := screen(t)
	a.selection.rows = []im.Message{a.chat.messages[0], a.chat.messages[2]}
	if err := a.forwardLocal("yang", true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := a.chat.messages[len(a.chat.messages)-1]
	if len(m.Record) != 2 {
		t.Fatal(m)
	}
	click(t, tt, "查看聊天记录 "+m.ID)
	if len(a.pane.record.hits) != 2 {
		t.Fatal("missing rows")
	}
	snapshot(t, tt, "record-detail")
	click(t, tt, "筛选聊天记录")
	tt.Type("暖色")
	tt.Frame()
	if len(a.pane.record.hits) != 1 || a.pane.record.hits[0] != 1 {
		t.Fatal(a.pane.record.hits)
	}
	tt.SetSize(730, 520)
	a.prefs.Dark = true
	tt.Frame()
	snapshot(t, tt, "record-filter")
	click(t, tt, "关闭面板")
	m.Record = nil
	m.Content = "[聊天记录] 测试组\n旧版记录仍能查看"
	m.Updated = m.Created + 1
	if _, err := a.db.Sync([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	if e := a.reloadTimeline(false); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	click(t, tt, "查看聊天记录 "+m.ID)
	if !tt.HasText("旧版记录仍能查看") {
		t.Fatal("legacy record missing")
	}
	if err := a.recallPreview(m); err != nil || a.pane.name != "" {
		t.Fatal("record stayed open", err)
	}
}

func TestRecordResolvesLegacyNumericSenders(t *testing.T) {
	a, tt := screen(t)
	a.members.people = map[string]protocol.Profile{
		"7399860197551276034": {Name: "曾梓铭"},
		"7508930611395117057": {Name: "周可建"},
	}
	legacy := im.Transcript("客户端问题反馈群", []im.Message{
		{SenderName: "7399860197551276034", Content: "拼多多闪退", Created: 100},
		{SenderName: "7508930611395117057", Content: "是虚拟机的问题", Created: 101},
	}, false)
	legacy.ID = "mf_legacy"
	legacy.ChatID = a.active
	legacy.Scope = "chat"
	legacy.Direction = "in"
	legacy.Created = 200
	legacy.Record[0].SenderID = ""
	legacy.Record[1].SenderID = ""
	if _, err := a.db.Save([]im.Message{legacy}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("曾梓铭：拼多多闪退") {
		t.Fatalf("inline record card did not resolve numeric sender ID: texts=%v", tt.Texts())
	}
	click(t, tt, "查看聊天记录 mf_legacy")
	tt.Frame()
	if !tt.HasText("曾梓铭") || !tt.HasText("周可建") {
		t.Fatalf("record detail did not resolve numeric sender IDs")
	}
	if tt.HasText("7399860197551276034") {
		t.Fatalf("raw numeric sender ID still visible in record detail")
	}
}
