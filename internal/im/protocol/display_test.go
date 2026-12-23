package protocol

import (
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

func TestParagraphEnvelope(t *testing.T) {
	for raw, want := range map[string]string{
		`<p><at user_id="201">@小安</at> 看一下</p>`: "@小安 看一下",
		"<p>一<br/>二</p>\n<p>三 &amp; 四</p>":      "一\n二\n三 & 四",
		"<p>未闭合":                  "<p>未闭合",
		"示例 <p>文本</p>":            "示例 <p>文本</p>",
		"<p><code>代码</code></p>":  "<p><code>代码</code></p>",
		"```html\n<p>示例</p>\n```": "```html\n<p>示例</p>\n```",
	} {
		got, _ := displayBody(4, pack(t, &pb.Text{Text: raw}))
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	raw := "<p>保留原文</p>"
	body, runs := im.DisplayContent(2, raw, []im.Fragment{{Code: true, End: len(raw)}}, "")
	if body != raw || len(runs) != 1 || !runs[0].Code {
		t.Fatal(body, runs)
	}
}

func TestCardCompatibilityBanner(t *testing.T) {
	const note = "Upgrade to the latest app version to view the content"
	card := &pb.Card{Header: &pb.Header{Title: "运营数据看板"}, Rich: &pb.Rich{
		Roots: []string{"photo", "hint"},
		Elements: &pb.Elements{Nodes: map[string]*pb.Element{
			"photo": {Tag: 2, Property: pack(t, &pb.InlinePhoto{Original: "banner", Width: 1728, Height: 576})},
			"hint":  {Tag: 3, Property: pack(t, &pb.TextValue{Text: note})},
		}},
	}}
	for summary, want := range map[string]string{"": "请在飞书中查看完整卡片", "运营数据看板": "请在飞书中查看完整卡片", "访问量 12": "访问量 12"} {
		card.Summary = summary
		body, runs := displayBody(im.CardMessage, pack(t, card))
		if body != "运营数据看板\n"+want || len(runs) != 1 || !runs[0].Heading || body[:runs[0].End] != "运营数据看板" {
			t.Fatal(body, runs)
		}
	}
	card.Rich.Elements.Nodes["hint"].Property = pack(t, &pb.TextValue{Text: "更新说明 " + note})
	body, runs := displayBody(im.CardMessage, pack(t, card))
	if len(runs) != 2 || runs[1].Photo == nil || body[runs[1].Start:runs[1].End] != "[图片]" {
		t.Fatal(body, runs)
	}
}
