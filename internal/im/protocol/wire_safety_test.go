package protocol

import (
	"context"
	"strings"
	"testing"

	"finch/internal/im"
	"google.golang.org/protobuf/encoding/protowire"
)

func TestMarkdownEmitsAnchorIDsAndRejectsBlankImageKey(t *testing.T) {
	richBytes, _, err := encodeMarkdownRich(Draft{
		Text:     "查看 [飞书文档](https://feishu.cn/docx/abc) 和 https://example.com/path",
		Markdown: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var anchorIDs []string
	b := richBytes
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			t.Fatal("invalid wire tag")
		}
		b = b[n:]
		if num == 7 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			anchorIDs = append(anchorIDs, s)
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		b = b[m:]
	}
	if len(anchorIDs) != 2 {
		t.Fatalf("expected 2 anchorIds in RichText field 7, got %v", anchorIDs)
	}

	if _, _, err := encodeMarkdownRich(Draft{
		Text:   "hello",
		Images: []im.Attachment{{Key: "", Image: true}},
	}); err == nil {
		t.Fatal("expected blank image key to return error instead of silently skipping")
	}
}

func TestCodeBlockLangIgnoresField3StyleRefBytes(t *testing.T) {
	var prop []byte
	prop = protowire.AppendTag(prop, 1, protowire.VarintType)
	prop = protowire.AppendVarint(prop, 22) // SCSS
	prop = protowire.AppendTag(prop, 3, protowire.BytesType)
	prop = protowire.AppendBytes(prop, []byte{0x08, 0x01, 0x10, 0x02}) // repeated StyleRef bytes
	if got := codeBlockLang(prop); got != "SCSS" {
		t.Fatalf("codeBlockLang = %q, want SCSS", got)
	}
}

func TestParseFrameSkipsJSONPayloadTypeField7(t *testing.T) {
	var raw []byte
	raw = protowire.AppendTag(raw, 7, protowire.BytesType)
	raw = protowire.AppendString(raw, "json")
	raw = protowire.AppendTag(raw, 8, protowire.BytesType)
	raw = protowire.AppendString(raw, `{"ping":1}`)
	p, err := parseFrame(raw)
	if err != nil || p != nil {
		t.Fatalf("expected JSON frame to be safely skipped, got p=%v err=%v", p, err)
	}

	// Non-IM Frontier service frames (service != 1) are safely skipped.
	var sideband []byte
	sideband = appendWireVarint(sideband, 3, 9)
	sideband = appendWireBytes(sideband, 8, []byte("opaque-sideband"))
	if p, err := parseFrame(sideband); err != nil || p != nil {
		t.Fatalf("expected non-IM service frame to be skipped, got p=%v err=%v", p, err)
	}

	// Newer packets placing command in field 11 when field 3 is omitted still decode cleanly.
	var pkt11 []byte
	pkt11 = appendWireVarint(pkt11, 2, 1)
	pkt11 = appendWireVarint(pkt11, 11, 200)
	var frame11 []byte
	frame11 = appendWireVarint(frame11, 3, 1)
	frame11 = appendWireBytes(frame11, 8, pkt11)
	if p, err := parseFrame(frame11); err != nil || p == nil || p.Command != 200 {
		t.Fatalf("expected field 11 command=200, got p=%+v err=%v", p, err)
	}
}

func TestLocationCardWithCoordsOnlyAndTruncatedTopNotice(t *testing.T) {
	var locRaw []byte
	locRaw = protowire.AppendTag(locRaw, 2, protowire.BytesType)
	locRaw = protowire.AppendString(locRaw, "113.3245")
	locRaw = protowire.AppendTag(locRaw, 3, protowire.BytesType)
	locRaw = protowire.AppendString(locRaw, "23.1064")
	txt, card := decodeLocation(locRaw)
	if card == nil || card.Lat != "23.1064" || card.Lng != "113.3245" || !strings.Contains(txt, "位置") {
		t.Fatalf("expected coord-only location card, got txt=%q card=%+v", txt, card)
	}

	// Truncated top-notice body must not parse as active.
	var badEntry []byte
	badEntry = protowire.AppendTag(badEntry, 1, protowire.VarintType)
	badEntry = protowire.AppendVarint(badEntry, 12345)
	badEntry = protowire.AppendTag(badEntry, 2, protowire.BytesType)
	badEntry = protowire.AppendBytes(badEntry, []byte{0x0a, 0x10, 0x08, 0x01}) // declared len 16, only 2 bytes
	var badResp []byte
	badResp = protowire.AppendTag(badResp, 1, protowire.BytesType)
	badResp = protowire.AppendBytes(badResp, badEntry)
	if n := parseTopNoticeResponse(badResp, "12345"); n.Active() {
		t.Fatalf("truncated top notice must not be active: %+v", n)
	}
}

func TestCardActionRejectsCoreIMWriteCommandsAndLoopbackInProd(t *testing.T) {
	c := New(Account{ID: "100", CanSend: true}, func(_ context.Context, _ []byte) ([]byte, error) {
		t.Fatal("gateway must not be called for disallowed card command")
		return nil, nil
	})
	msg := im.Message{ID: "555", ChatID: "9001"}
	if _, err := c.TriggerCardAction(context.Background(), msg, im.CardButton{Cmd: PutMessage, Method: cardActionMethodCmd}); err == nil {
		t.Fatal("expected core PutMessage command to be rejected by card action")
	}
	if trustedCardActionHost("http://127.0.0.1:8080/action") {
		t.Fatal("production card action host must reject loopback HTTP")
	}
}
