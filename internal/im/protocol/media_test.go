package protocol

import (
	"encoding/hex"
	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"fmt"
	"google.golang.org/protobuf/proto"
	"testing"
)

// Synthetic wire fixtures for image and file attachment messages.
func TestMediaWire(t *testing.T) {
	for _, tt := range []struct {
		kind       int32
		body, send string
		want       im.Attachment
	}{
		{5, "0a0d120618a006209003220370696320d209", "12037069635203706963", im.Attachment{Key: "pic", Width: 800, Height: 400, Image: true, Size: 1234}},
		{5, "12060a0470696332", "", im.Attachment{Key: "pic2", Image: true}},
		{3, "0a03646f631208746573742e74787418c102220a746578742f706c61696e", "3203646f635a08746573742e747874620a746578742f706c61696e68c102", im.Attachment{Key: "doc", Name: "test.txt", Size: 321, MIME: "text/plain"}},
	} {
		data, err := hex.DecodeString(tt.body)
		if err != nil {
			t.Fatal(err)
		}
		src := &pb.Message{Id: "m", Chat: "ch", Kind: tt.kind, Body: data}
		m, err := message(src, Chat{})
		if err != nil || m.Attachment == nil || *m.Attachment != tt.want {
			t.Fatalf("decode %+v %v", m.Attachment, err)
		}
		src.Removed = true
		tombstone, err := message(src, Chat{})
		if err != nil || tombstone.Attachment != nil {
			t.Fatal(tombstone, err)
		}
		if tt.send == "" {
			continue
		}
		var req pb.Send
		if err = encodeBody(&req, Draft{Attachment: m.Attachment}); err != nil {
			t.Fatal(err)
		}
		raw, err := proto.Marshal(req.Content)
		if err != nil || req.Kind != tt.kind || fmt.Sprintf("%x", raw) != tt.send {
			t.Fatalf("send %x %v", raw, err)
		}
	}
}

func TestInvalidMedia(t *testing.T) {
	for _, d := range []Draft{
		{Attachment: &im.Attachment{Image: true}},
		{Attachment: &im.Attachment{Key: "k", Name: "../x"}},
		{Attachment: &im.Attachment{Key: "k", Name: "x", Size: -1}},
		{Attachment: &im.Attachment{Key: "k", Image: true}, Text: "lost caption"},
	} {
		if encodeBody(&pb.Send{}, d) == nil {
			t.Fatal("accepted invalid media")
		}
	}
	if attachment(5, []byte{0xff}) != nil || attachment(3, nil) != nil {
		t.Fatal("bad attachment")
	}
}

func TestCardFallbackAndInline(t *testing.T) {
	for _, tc := range []struct {
		card *pb.Card
		want string
	}{
		{&pb.Card{Summary: "系统通知"}, "系统通知"},
		{&pb.Card{Header: &pb.Header{Title: "活动"}, Summary: "活动"}, "活动"},
		{&pb.Card{Header: &pb.Header{Title: "备用", MainTitle: "公告"}, Summary: "已更新"}, "公告\n已更新"},
		{&pb.Card{}, "[卡片]"},
	} {
		data, err := proto.Marshal(tc.card)
		if err != nil || summary(im.CardMessage, data) != tc.want {
			t.Fatal(tc, err)
		}
	}
	prop, err := proto.Marshal(&pb.InlinePhoto{Original: "cover"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := proto.Marshal(&pb.Card{Header: &pb.Header{MainTitle: "图片"}, Rich: &pb.Rich{Elements: &pb.Elements{Nodes: map[string]*pb.Element{"1": {Tag: 2, Property: prop}}}}})
	if err != nil {
		t.Fatal(err)
	}
	body, marks := displayBody(im.CardMessage, data)
	if len(marks) != 2 || !marks[0].Heading || marks[1].Photo == nil || marks[1].Photo.Key != "cover" || body[marks[1].Start:marks[1].End] != "[图片]" {
		t.Fatal(body, marks)
	}
	if text, _ := displayBody(im.CardMessage, []byte{255}); text != "[卡片]" {
		t.Fatal(text)
	}
}
