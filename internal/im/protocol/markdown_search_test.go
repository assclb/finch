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

func TestMarkdownPostCodeBlockAndRichText(t *testing.T) {
	var seenKind int32
	var seenRichBytes []byte
	var seenNotify []int64

	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		if pkt.Command != PutMessage {
			t.Fatalf("cmd = %d, want %d", pkt.Command, PutMessage)
		}
		b := pkt.Payload
		var cid string
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			b = b[n:]
			switch num {
			case 1:
				v, m := protowire.ConsumeVarint(b)
				seenKind = int32(v)
				b = b[m:]
			case 2:
				cb, m := protowire.ConsumeBytes(b)
				b = b[m:]
				for len(cb) > 0 {
					cnum, ctyp, cn := protowire.ConsumeTag(cb)
					cb = cb[cn:]
					if cnum == 14 && ctyp == protowire.BytesType {
						rb, cm := protowire.ConsumeBytes(cb)
						seenRichBytes = append([]byte(nil), rb...)
						cb = cb[cm:]
					} else {
						cm := protowire.ConsumeFieldValue(cnum, ctyp, cb)
						cb = cb[cm:]
					}
				}
			case 6:
				s, m := protowire.ConsumeString(b)
				cid = s
				b = b[m:]
			case 14:
				v, m := protowire.ConsumeVarint(b)
				seenNotify = append(seenNotify, int64(v))
				b = b[m:]
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				b = b[m:]
			}
		}
		resp, _ := proto.Marshal(&pb.Receipt{
			Message: &pb.Message{Id: "88888", Chat: "9001", Cid: cid, Sender: "100"},
		})
		return proto.Marshal(&pb.Packet{Command: PutMessage, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
	})

	md := "# 标题\n\n请 @张三 看代码：\n```go\nfmt.Println(\"hi\")\n```\n- **重点** [文档](https://feishu.cn)"
	if !HasMarkdownFence(md) {
		t.Fatal("HasMarkdownFence should detect fenced code block")
	}
	chat := Chat{ID: "9001", SelfID: "100", Type: im.Group}
	id, err := client.Post(t.Context(), chat, Draft{
		Key:      "md-1",
		Text:     md,
		Mentions: []im.Mention{{Name: "张三", UserID: "201"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "88888" || seenKind != postMessageType || len(seenNotify) != 1 || seenNotify[0] != 201 {
		t.Fatalf("id=%q kind=%d notify=%v", id, seenKind, seenNotify)
	}
	var rich pb.Rich
	if err := decode.Unmarshal(seenRichBytes, &rich); err != nil {
		t.Fatal(err)
	}
	if len(rich.Roots) != 1 || rich.Elements.Nodes[rich.Roots[0]].Tag != tagDocs {
		t.Fatalf("expected DOCS root element, got %+v", rich.Roots)
	}
	hasCode, hasLink, hasAt, hasUL := false, false, false, false
	for _, node := range rich.Elements.Nodes {
		switch node.Tag {
		case tagCodeBlockV2:
			codeText, lang := codeBlockV2TextAndLang(node.Property)
			if strings.Contains(codeText, `fmt.Println("hi")`) && lang == "Go" {
				hasCode = true
			}
		case tagLink:
			var link pb.Link
			if decode.Unmarshal(node.Property, &link) == nil && link.Href == "https://feishu.cn" && link.Text == "文档" {
				hasLink = true
			}
		case tagAt:
			hasAt = true
		case tagUL:
			hasUL = true
		}
	}
	if !hasCode || !hasLink || !hasAt || !hasUL {
		t.Fatalf("missing markdown nodes: code=%v link=%v at=%v ul=%v", hasCode, hasLink, hasAt, hasUL)
	}

	body, frags := PreviewMarkdown("更新说明", "- **重点** `fn()` ~~旧~~\n> 引用一句\n```js\n111\n```\n- **Windows**：\n  ```powershell\n  .\\install.ps1\n  powershell -ExecutionPolicy Bypass -File .\\install.ps1\n  ```")
	if !strings.Contains(body, "更新说明") || !strings.Contains(body, "• 重点 fn() 旧") {
		t.Fatalf("unexpected preview body: %q", body)
	}
	var sawPS bool
	for _, f := range frags {
		if f.Code && f.Lang == "PowerShell" {
			got := body[f.Start:f.End]
			if !strings.HasPrefix(got, `.\install.ps1`) || !strings.Contains(got, "-ExecutionPolicy Bypass") {
				t.Fatalf("indented powershell code block not dedented/decoded cleanly: %q", got)
			}
			sawPS = true
		}
	}
	if !sawPS {
		t.Fatalf("missing PowerShell CODE_BLOCK_V2 fragment in preview: %+v", frags)
	}
	var gotHead, gotBold, gotInline, gotStrike, gotQuote, gotJS bool
	for _, f := range frags {
		if f.Heading {
			gotHead = true
		}
		if f.Bold {
			gotBold = true
		}
		if f.InlineCode {
			gotInline = true
		}
		if f.Strike {
			gotStrike = true
		}
		if f.Quote {
			gotQuote = true
		}
		if f.Code && f.Lang == "JavaScript" {
			gotJS = true
		}
	}
	if !gotHead || !gotBold || !gotInline || !gotStrike || !gotQuote || !gotJS {
		t.Fatalf("missing rich fragments: head=%v bold=%v inline=%v strike=%v quote=%v js=%v frags=%+v",
			gotHead, gotBold, gotInline, gotStrike, gotQuote, gotJS, frags)
	}
}

func TestUniversalSearchAndOpenDirectChat(t *testing.T) {
	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		switch pkt.Command {
		case UniversalSearch:
			var resp []byte
			addResult := func(id string, typ uint64, title, summary string) {
				var r []byte
				r = protowire.AppendTag(r, 1, protowire.BytesType)
				r = protowire.AppendString(r, id)
				r = protowire.AppendTag(r, 2, protowire.VarintType)
				r = protowire.AppendVarint(r, typ)
				r = protowire.AppendTag(r, 3, protowire.BytesType)
				r = protowire.AppendString(r, title)
				r = protowire.AppendTag(r, 4, protowire.BytesType)
				r = protowire.AppendString(r, summary)
				resp = protowire.AppendTag(resp, 2, protowire.BytesType)
				resp = protowire.AppendBytes(resp, r)
			}
			addResult("201", 1, "<h>陈</h>一宁", "研发部")
			addResult("9002", 3, "<h>研发</h>群", "12 人")
			addResult("5555", 5, "张三", "关于<h>上线</h>排期")
			return proto.Marshal(&pb.Packet{Command: ackCommand, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
		case PutChat:
			conv, _ := proto.Marshal(&pb.Conversation{Id: "7001", Type: 1})
			var resp []byte
			resp = protowire.AppendTag(resp, 1, protowire.BytesType)
			resp = protowire.AppendBytes(resp, conv)
			return proto.Marshal(&pb.Packet{Command: PutChat, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
		default:
			t.Fatalf("unexpected cmd %d", pkt.Command)
			return nil, nil
		}
	})

	items, err := client.Search(t.Context(), "陈", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Kind != SearchUser || items[0].Title != "陈一宁" || items[1].Kind != SearchGroup || items[2].Kind != SearchMessage {
		t.Fatalf("unexpected search results: %+v", items)
	}
	chatID, err := client.OpenDirectChat(t.Context(), "201")
	if err != nil || chatID != "7001" {
		t.Fatalf("OpenDirectChat = %q, %v", chatID, err)
	}
}
