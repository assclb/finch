package desktop

import (
	"strings"
	"testing"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func TestVoiceBubbleAndShareCardsRender(t *testing.T) {
	a, tt := screen(t)
	voiceMsg := im.Message{
		ID: "v-msg", ChatID: "studio", ChatName: "产品设计组", ChatType: im.Group,
		From: "lin", SenderName: "林小满", Direction: "in", Scope: "chat",
		Type: im.AudioMessage, Created: 9999999990, Position: 90,
		Content: "[语音 15\"] 帮我看一下新方案",
		Attachment: &im.Attachment{
			Key: "v-key", Name: "语音.opus", MIME: "audio/opus",
			Duration: 15200, Transcript: "帮我看一下新方案",
		},
	}
	shareGroup := im.Message{
		ID: "sg-msg", ChatID: "studio", ChatName: "产品设计组", ChatType: im.Group,
		From: "lin", SenderName: "林小满", Direction: "in", Scope: "chat",
		Type: im.ShareGroupMessage, Created: 9999999991, Position: 91,
		Content: "[群名片] 客户端研发",
		Share:   &im.ShareCard{Kind: "group", ID: "release", Title: "客户端研发", Subtitle: "15 名成员"},
	}
	if _, err := a.db.Save([]im.Message{voiceMsg, shareGroup}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("15\"") || !tt.HasText("帮我看一下新方案") {
		t.Fatal("expected inline voice bubble with duration and voice-to-text transcript")
	}
	if !tt.HasText("群名片") || !tt.HasText("进入群聊") {
		t.Fatal("expected group share card to render")
	}
	click(t, tt, "群名片 客户端研发")
	tt.Frame()
	if a.active != "release" {
		t.Fatalf("expected clicking group share card to switch to release chat, got %q", a.active)
	}
}

func TestNestedTranscriptDrillDownAndBack(t *testing.T) {
	a, tt := screen(t)
	inner := im.Transcript("内层小组", []im.Message{
		{From: "lin", SenderName: "林小满", Created: 100, Type: 4, Content: "内层详细结论"},
	}, false)
	outer := im.Transcript("外层群聊", []im.Message{inner}, false)
	outer.ID = "rec-outer"
	outer.ChatID = "studio"
	outer.ChatName = "产品设计组"
	outer.ChatType = im.Group
	outer.Direction = "in"
	outer.Scope = "chat"
	outer.Created = 9999999995
	outer.Position = 95

	if _, err := a.db.Save([]im.Message{outer}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click(t, tt, "查看聊天记录 rec-outer")
	tt.Frame()
	if !tt.HasText("外层群聊的聊天记录") {
		t.Fatal("expected outer transcript panel")
	}
	click(t, tt, "展开嵌套记录 内层小组的聊天记录")
	tt.Frame()
	if !tt.HasText("内层小组的聊天记录") || !tt.HasText("内层详细结论") {
		t.Fatal("expected nested transcript content after drill-down")
	}
	click(t, tt, "返回上一层记录")
	tt.Frame()
	if !tt.HasText("外层群聊的聊天记录") {
		t.Fatal("expected back button to restore outer transcript")
	}
}

func TestCodeSyntaxHighlightProducesColoredSpans(t *testing.T) {
	code := "// comment\nfunc main() {\n\ts := \"hello\"\n\tn := 42\n}"
	ink := ui.Hex("#202634")
	spans := highlightCodeSpans(code, "go", false, ink)
	if len(spans) < 5 {
		t.Fatalf("expected multiple highlighted spans, got %d", len(spans))
	}
	var rebuilt strings.Builder
	colored := 0
	for _, sp := range spans {
		rebuilt.WriteString(sp.Text)
		if sp.Color != ink {
			colored++
		}
	}
	if rebuilt.String() != code {
		t.Fatalf("rebuilt code mismatch:\ngot:  %q\nwant: %q", rebuilt.String(), code)
	}
	if colored < 4 {
		t.Fatalf("expected comment, keyword, string, and number to be colored, got %d colored spans", colored)
	}
}
