package protocol

import (
	"context"
	"strings"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestEncodeMixedImagePostPlainAndMarkdown(t *testing.T) {
	// Plain mode (Markdown=false) with mentions and images must NOT parse *stars* or # heading.
	plainDraft := Draft{
		Text:     "#123 *keep* @小王 看图",
		Mentions: []im.Mention{{Name: "小王", UserID: "201"}},
		Images: []im.Attachment{
			{Key: "img-key-1", Image: true, Width: 800, Height: 600, Size: 12345},
			{Key: "img-key-2", Image: true, Width: 400, Height: 300, Size: 6789},
		},
	}
	richBytes, notify, err := encodeMarkdownRich(plainDraft)
	if err != nil {
		t.Fatal(err)
	}
	if len(notify) != 1 || notify[0] != 201 {
		t.Fatalf("unexpected notify list: %v", notify)
	}
	// Verify RichText.imageIds (field 5) and atIds (field 6).
	var imageIDs, atIDs []string
	b := richBytes
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			t.Fatal("invalid wire tag")
		}
		b = b[n:]
		if num == 5 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			imageIDs = append(imageIDs, s)
			b = b[m:]
			continue
		}
		if num == 6 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			atIDs = append(atIDs, s)
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		b = b[m:]
	}
	if len(imageIDs) != 2 || len(atIDs) != 1 {
		t.Fatalf("expected 2 imageIds and 1 atId, got imageIds=%v atIDs=%v", imageIDs, atIDs)
	}

	// PreviewDraft must preserve literal #123 *keep*, mention fragment, and 2 photo fragments.
	text, frags := PreviewDraft(plainDraft)
	if !strings.Contains(text, "#123 *keep*") {
		t.Fatalf("plain mixed post altered markdown symbols: %q", text)
	}
	photos := 0
	mentions := 0
	for _, f := range frags {
		if f.Photo != nil {
			photos++
		}
		if f.MentionID == "201" {
			mentions++
		}
	}
	if photos != 2 || mentions != 1 {
		t.Fatalf("expected 2 photos and 1 mention fragment, got photos=%d mentions=%d text=%q frags=%+v", photos, mentions, text, frags)
	}

	// Markdown mode (Markdown=true) with image parses **bold** and embeds image.
	mdDraft := Draft{
		Title:    "周报",
		Text:     "**核心结论**",
		Markdown: true,
		Images:   []im.Attachment{{Key: "img-md-1", Image: true, Width: 320, Height: 240}},
	}
	mdText, mdFrags := PreviewDraft(mdDraft)
	if !strings.Contains(mdText, "周报") || !strings.Contains(mdText, "核心结论") || strings.Contains(mdText, "**") {
		t.Fatalf("unexpected markdown mixed preview: %q", mdText)
	}
	hasBold, hasPhoto := false, false
	for _, f := range mdFrags {
		if f.Bold {
			hasBold = true
		}
		if f.Photo != nil && f.Photo.Key == "img-md-1" {
			hasPhoto = true
		}
	}
	if !hasBold || !hasPhoto {
		t.Fatalf("expected bold + photo fragments, got %+v", mdFrags)
	}
}

func TestSendSyncToChatWireField(t *testing.T) {
	checkSyncField := func(payload []byte) (hasInThread bool, hasSyncToChat bool) {
		b := payload
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				t.Fatal("invalid wire tag")
			}
			b = b[n:]
			if typ == protowire.VarintType {
				v, m := protowire.ConsumeVarint(b)
				b = b[m:]
				if num == 12 && v == 1 {
					hasInThread = true
				}
				if num == 17 && v == 1 {
					hasSyncToChat = true
				}
				continue
			}
			m := protowire.ConsumeFieldValue(num, typ, b)
			b = b[m:]
		}
		return
	}

	for _, tc := range []struct {
		name     string
		markdown bool
	}{
		{name: "plain_text", markdown: false},
		{name: "markdown_post", markdown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var captured []byte
			ex := func(_ context.Context, raw []byte) ([]byte, error) {
				var pkt pb.Packet
				if err := proto.Unmarshal(raw, &pkt); err != nil {
					t.Fatal(err)
				}
				if pkt.Command != PutMessage {
					t.Fatalf("cmd = %d, want %d", pkt.Command, PutMessage)
				}
				captured = append([]byte(nil), pkt.Payload...)
				receipt, _ := proto.Marshal(&pb.Receipt{
					Message: &pb.Message{
						Id:     "70001",
						Cid:    "cid-sync-1",
						Chat:   "c-group",
						Sender: "100",
					},
				})
				return proto.Marshal(&pb.Packet{Command: PutMessage, PayloadType: 1, Cid: pkt.Cid, Payload: receipt})
			}
			c := New(Account{ID: "100", Name: "我", CanSend: true}, ex)
			chat := Chat{ID: "c-group", Type: im.Group, SelfID: "100"}
			id, err := c.Post(context.Background(), chat, Draft{
				Key:        "cid-sync-1",
				Root:       "60001",
				Parent:     "60001",
				InThread:   true,
				SyncToChat: true,
				Markdown:   tc.markdown,
				Text:       "同步发到群里",
			})
			if err != nil {
				t.Fatal(err)
			}
			if id != "70001" {
				t.Fatalf("unexpected msg id %q", id)
			}
			inThread, syncToChat := checkSyncField(captured)
			if !inThread || !syncToChat {
				t.Fatalf("expected inThread=true syncToChat=true, got inThread=%v syncToChat=%v", inThread, syncToChat)
			}
		})
	}
}

func TestParseTopNoticeResponse(t *testing.T) {
	buildResp := func(chatID int64, kind int64, msgID int64, docURL string, version int64, closed bool) []byte {
		var content []byte
		content = protowire.AppendTag(content, 1, protowire.VarintType)
		content = protowire.AppendVarint(content, uint64(kind))
		if msgID > 0 {
			content = protowire.AppendTag(content, 2, protowire.VarintType)
			content = protowire.AppendVarint(content, uint64(msgID))
		}
		if docURL != "" {
			var ann []byte
			ann = protowire.AppendTag(ann, 4, protowire.BytesType)
			ann = protowire.AppendString(ann, docURL)
			content = protowire.AppendTag(content, 3, protowire.BytesType)
			content = protowire.AppendBytes(content, ann)
		}
		var body []byte
		body = protowire.AppendTag(body, 1, protowire.BytesType)
		body = protowire.AppendBytes(body, content)
		body = protowire.AppendTag(body, 2, protowire.VarintType)
		body = protowire.AppendVarint(body, uint64(version))
		if closed {
			body = protowire.AppendTag(body, 3, protowire.VarintType)
			body = protowire.AppendVarint(body, 1)
		}
		var entry []byte
		entry = protowire.AppendTag(entry, 1, protowire.VarintType)
		entry = protowire.AppendVarint(entry, uint64(chatID))
		entry = protowire.AppendTag(entry, 2, protowire.BytesType)
		entry = protowire.AppendBytes(entry, body)
		var resp []byte
		resp = protowire.AppendTag(resp, 1, protowire.BytesType)
		resp = protowire.AppendBytes(resp, entry)
		return resp
	}

	msgRaw := buildResp(123456, TopNoticeMessage, 998877, "", 5, false)
	n1 := parseTopNoticeResponse(msgRaw, "123456")
	if !n1.Active() || n1.Kind != TopNoticeMessage || n1.MessageID != "998877" || n1.NoticeVersion != 5 {
		t.Fatalf("unexpected message top notice: %+v", n1)
	}

	annRaw := buildResp(123456, TopNoticeAnnouncement, 0, "https://example.feishu.cn/docx/abc", 8, false)
	n2 := parseTopNoticeResponse(annRaw, "123456")
	if !n2.Active() || n2.Kind != TopNoticeAnnouncement || n2.DocURL != "https://example.feishu.cn/docx/abc" {
		t.Fatalf("unexpected announcement top notice: %+v", n2)
	}

	closedRaw := buildResp(123456, TopNoticeMessage, 998877, "", 5, true)
	n3 := parseTopNoticeResponse(closedRaw, "123456")
	if n3.Active() {
		t.Fatalf("closed notice must not be active: %+v", n3)
	}
}

func TestConversationCrossTenant(t *testing.T) {
	var raw []byte
	raw = protowire.AppendTag(raw, 1, protowire.BytesType)
	raw = protowire.AppendString(raw, "chat-ext")
	raw = protowire.AppendTag(raw, 41, protowire.VarintType)
	raw = protowire.AppendVarint(raw, 1)
	var conv pb.Conversation
	if err := proto.Unmarshal(raw, &conv); err != nil {
		t.Fatal(err)
	}
	if !conversationCrossTenant(&conv) {
		t.Fatal("expected isCrossTenant field 41 to be true")
	}
	if conversationCrossTenant(&pb.Conversation{Id: "chat-internal"}) {
		t.Fatal("expected internal conversation to return false")
	}
}
