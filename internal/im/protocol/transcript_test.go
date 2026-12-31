package protocol

import (
	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestTranscriptDetailed(t *testing.T) {
	line := &pb.Message{Kind: 4, Sender: "林小满", Created: 54, Body: pack(t, &pb.Text{Text: "第一行\n第二行"})}
	removed := &pb.Message{Kind: 4, Removed: true, Body: pack(t, &pb.Text{Text: "不显示"})}
	record := &pb.Transcript{Name: "组", Messages: []*pb.Message{line, removed, {Kind: 11}}}
	for range 98 {
		record.Messages = append(record.Messages, line)
	}
	msg, e := message(&pb.Message{Chat: "a", Id: "x", Kind: 11, Body: pack(t, record)}, Chat{ID: "a", Type: im.Group})
	if e != nil || len(msg.Record) != 100 || strings.Contains(msg.Content, "不显示") || !strings.HasSuffix(msg.Content, "\n…") {
		t.Fatal(e, len(msg.Record))
	}
	name, body := msg.Record[0].Split(msg.Content)
	if name != "林小满" || body != "第一行\n第二行" || msg.Record[0].Created != 54 {
		t.Fatal(name, body)
	}
	_, text := msg.Record[2].Split(msg.Content)
	if text != "[聊天记录]" {
		t.Fatal(text)
	}
}

func TestTranscriptResolvesChattersP2PTitleAndMedia(t *testing.T) {
	imgBody := pack(t, &pb.ImageBody{
		ImageV2:    &pb.ImageSetV2{ImageKey: "img_v3_sample"},
		OriginSize: 2048,
	})
	base := pack(t, &pb.Transcript{
		Messages: []*pb.Message{
			{Kind: 4, Sender: "7399860197551276034", Created: 100, Body: pack(t, &pb.Text{Text: "请看截图"})},
			{Kind: 5, Sender: "7508930611395117057", Created: 101, Body: imgBody},
		},
	})
	// Append p2p_creator_name (4), p2p_partner_name (5), and chatters map (6).
	appendChatter := func(dst []byte, id, name string) []byte {
		var info []byte
		info = protowire.AppendTag(info, 1, protowire.BytesType)
		info = protowire.AppendString(info, id)
		info = protowire.AppendTag(info, 2, protowire.BytesType)
		info = protowire.AppendString(info, name)
		var entry []byte
		entry = protowire.AppendTag(entry, 1, protowire.BytesType)
		entry = protowire.AppendString(entry, id)
		entry = protowire.AppendTag(entry, 2, protowire.BytesType)
		entry = protowire.AppendBytes(entry, info)
		dst = protowire.AppendTag(dst, 6, protowire.BytesType)
		return protowire.AppendBytes(dst, entry)
	}
	raw := append([]byte(nil), base...)
	raw = protowire.AppendTag(raw, 4, protowire.BytesType)
	raw = protowire.AppendString(raw, "曾梓铭")
	raw = protowire.AppendTag(raw, 5, protowire.BytesType)
	raw = protowire.AppendString(raw, "周可建")
	raw = appendChatter(raw, "7399860197551276034", "曾梓铭")
	raw = appendChatter(raw, "7508930611395117057", "周可建")

	msg, err := message(&pb.Message{Chat: "c1", Id: "m1", Kind: 11, Body: raw}, Chat{ID: "c1", Type: im.Group})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg.Content, "[聊天记录] 曾梓铭和周可建\n") {
		t.Fatalf("expected P2P title, got %q", msg.Content)
	}
	if len(msg.Record) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(msg.Record))
	}
	s0, b0 := msg.Record[0].Split(msg.Content)
	if s0 != "曾梓铭" || b0 != "请看截图" || msg.Record[0].SenderID != "7399860197551276034" {
		t.Fatalf("line 0 mismatch: sender=%q body=%q id=%q", s0, b0, msg.Record[0].SenderID)
	}
	s1, b1 := msg.Record[1].Split(msg.Content)
	if s1 != "周可建" || b1 != "[图片]" || msg.Record[1].SenderID != "7508930611395117057" {
		t.Fatalf("line 1 mismatch: sender=%q body=%q id=%q", s1, b1, msg.Record[1].SenderID)
	}
	if msg.Record[1].Attachment == nil || !msg.Record[1].Attachment.Image || msg.Record[1].Attachment.Key != "img_v3_sample" {
		t.Fatalf("expected preserved image attachment, got %+v", msg.Record[1].Attachment)
	}
}

func TestTranscriptDecodesJSONCardContent(t *testing.T) {
	// Feishu JSON card message carries json_card payload in field 20 of CardContent.
	var cardBody []byte
	cardJSON := `{"header":{"title":{"tag":"plain_text","content":"发布告警"}},"elements":[{"tag":"markdown","content":"订单服务 P99 延迟升高"}]}`
	cardBody = protowire.AppendTag(cardBody, 20, protowire.BytesType)
	cardBody = protowire.AppendString(cardBody, cardJSON)

	raw := pack(t, &pb.Transcript{
		Name: "告警群",
		Messages: []*pb.Message{
			{Kind: im.CardMessage, Sender: "告警机器人", Created: 300, Body: cardBody},
		},
	})
	msg, err := message(&pb.Message{Chat: "c1", Id: "mf-card", Kind: im.TranscriptMessage, Body: raw}, Chat{ID: "c1", Type: im.Group})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Record) != 1 {
		t.Fatalf("expected 1 record line, got %d", len(msg.Record))
	}
	_, body := msg.Record[0].Split(msg.Content)
	if !strings.Contains(body, "发布告警") || !strings.Contains(body, "订单服务 P99 延迟升高") {
		t.Fatalf("expected JSON card title and body decoded in transcript, got %q", body)
	}
}
