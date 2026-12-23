package protocol

import (
	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"testing"
)

func TestMentionTextAndPhotoOffsets(t *testing.T) {
	raw := `<at user_id="123">@小安</at> 和 <at user_id='ou_2'>陈可</at> 看一下`
	want := "@小安 和 @陈可 看一下"
	body := pack(t, &pb.Text{Text: raw})
	if text, _ := displayBody(4, body); text != want || summary(4, body) != want {
		t.Fatal(text)
	}
	rich := &pb.Rich{Roots: []string{"a", "b"}, Elements: &pb.Elements{Nodes: map[string]*pb.Element{
		"a": {Tag: 1, Property: pack(t, &pb.TextValue{Text: raw})},
		"b": {Tag: 2, Property: pack(t, &pb.InlinePhoto{Original: "cover"})},
	}}}
	text, marks := displayBody(2, pack(t, &pb.Post{Rich: rich}))
	if text != want+"[图片]" || len(marks) != 1 || marks[0].Start != len(want) || marks[0].End != len(text) || marks[0].Photo == nil {
		t.Fatal(text, marks)
	}
	for _, s := range []string{"a@b.com <abc>", `<at user_id="1">未闭合`, "\x60\x60\x60" + raw + "\x60\x60\x60"} {
		if im.MentionText(s) != s {
			t.Fatal("unexpected rewrite", s)
		}
	}
}
