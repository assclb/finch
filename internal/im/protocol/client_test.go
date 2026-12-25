package protocol

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	v, err := os.ReadFile("testdata/" + name + ".pb")
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func pack(t testing.TB, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGatewayPackets(t *testing.T) {
	inbox := fixture(t, "feed")
	history := fixture(t, "history")
	receipt := pack(t, &pb.Receipt{Message: &pb.Message{Id: "assigned", Chat: "demo", Sender: "11", Cid: "stable"}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p pb.Packet
		raw, err := io.ReadAll(r.Body)
		if err != nil || proto.Unmarshal(raw, &p) != nil || p.Cid == "" || p.PayloadType != 1 || r.Method != "POST" {
			http.Error(w, "invalid", 400)
			return
		}
		switch p.Command {
		case PullFeed:
			var req pb.FeedRequest
			if proto.Unmarshal(p.Payload, &req) != nil || req.Pull != 1 || req.Type != 1 {
				t.Error("invalid feed")
			}
			p.Payload = inbox
		case PullPositions:
			var req pb.HistoryRequest
			if proto.Unmarshal(p.Payload, &req) != nil || req.Chat != "demo" || len(req.Positions) != 50 || req.Positions[0] != 53 || req.Positions[49] != 4 {
				t.Error("bad position range")
			}
			p.Payload = history
		case PutMessage:
			var req pb.Send
			if proto.Unmarshal(p.Payload, &req) != nil || req.Cid != "stable" || req.Parent != "parent" || req.Root != "root" || req.InThread || len(req.NotifyUsers) != 1 || req.NotifyUsers[0] != 22 || flatten(req.Content.GetRich()) != "你好 @小林，@小林" {
				t.Error("bad send")
			}
			p.Payload = receipt
		default:
			http.Error(w, "invalid", 400)
			return
		}
		resp, err := proto.Marshal(&p)
		if err != nil {
			t.Error(err)
			return
		}
		w.Write(resp)
	}))
	defer server.Close()
	client := New(Account{ID: "11", CanSend: true}, HTTPExchange(server.Client(), server.URL))
	box, err := client.List(t.Context(), "", "")
	if err != nil || len(box.Chats) != 1 || box.Next != "1234567890123456789" {
		t.Fatal(box, err)
	}
	chat := box.Chats[0]
	if chat.Name != "设计组" || chat.Position != 53 || chat.Last.Content != "下午见" || chat.Members != 8 {
		t.Fatal(chat)
	}
	page, err := client.History(t.Context(), chat, "")
	if err != nil || len(page.Messages) != 2 || page.Next != "3" {
		t.Fatal(page, err)
	}
	a, b := page.Messages[0], page.Messages[1]
	if a.ID != "9200000000000000001" || a.Position != 52 || a.ChatID != chat.ID || a.Content != "收到" || b.Parent != a.ID || b.Anchor != "thread" || b.Direction != "out" {
		t.Fatal(page)
	}
	id, err := client.Post(t.Context(), chat, Draft{Key: "stable", Parent: "parent", Root: "root", Text: "你好 @小林，@小林", Mentions: []im.Mention{{UserID: "22", Name: "小林"}}})
	if err != nil || id != "assigned" {
		t.Fatal(err, id)
	}
}

func TestRejectUnconfirmed(t *testing.T) {
	chat := Chat{ID: "chat", SelfID: "11"}
	var calls int
	c := New(Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		calls++
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		m := &pb.Message{Id: "assigned", Chat: "chat", Cid: "key", Sender: "11"}
		switch calls {
		case 1:
			p.Cid = "wrong"
		case 2:
			p.Status = 1
		case 3:
			m.Chat = "other"
		case 4:
			m.Cid = "other"
		case 5:
			m.Sender = "other"
		case 7:
			m.Id = "-1"
		case 6:
			m.Id = ""
		}
		p.Payload = pack(t, &pb.Receipt{Message: m})
		return pack(t, &p), nil
	})
	if _, err := c.Send(t.Context(), chat, "key", "", "hello"); !errors.Is(err, ErrReadOnly) {
		t.Fatal(err)
	}
	c.user.CanSend = true
	if _, err := c.List(t.Context(), "22", ""); !errors.Is(err, ErrAccount) || calls != 0 {
		t.Fatal(err, calls)
	}
	for range 7 {
		if id, err := c.Send(t.Context(), chat, "key", "", "hello"); err == nil || id != "" {
			t.Fatal(calls, id)
		}
	}
}

func TestGatewayPush(t *testing.T) {
	original := fixture(t, "push")
	var frame pb.Frame
	if err := proto.Unmarshal(original, &frame); err != nil {
		t.Fatal(err)
	}
	for _, enc := range []string{"pb", "gzip", "", "deflate", "zlib"} {
		var out bytes.Buffer
		var compressor io.WriteCloser
		switch enc {
		case "pb":
			out.Write(frame.Payload)
		case "gzip", "":
			compressor = gzip.NewWriter(&out)
		default:
			compressor = zlib.NewWriter(&out)
		}
		if compressor != nil {
			compressor.Write(frame.Payload)
			compressor.Close()
		}
		rows, err := DecodeFrame(pack(t, &pb.Frame{Payload: out.Bytes(), Encoding: enc}), "11")
		if err != nil || len(rows) != 2 || !rows[0].Mentioned || rows[0].Content != "收到" || rows[1].Direction != "out" || rows[1].Parent != rows[0].ID {
			t.Fatal(enc, rows, err)
		}
	}
	for _, bad := range [][]byte{nil, original[:len(original)-2], pack(t, &pb.Frame{Encoding: "gzip", Payload: []byte("oops")})} {
		if _, e := DecodeFrame(bad, "11"); e == nil {
			t.Error("invalid frame accepted")
		}
	}
}

func TestRichTreeAndRemoval(t *testing.T) {
	rich := &pb.Rich{Roots: []string{"root"}, Elements: &pb.Elements{Nodes: map[string]*pb.Element{
		"root": {Tag: 27, Children: []string{"a", "b", "root"}},
		"a":    {Tag: 28, Children: []string{"link"}},
		"b":    {Tag: 28, Children: []string{"img"}},
		"link": {Tag: 6, Property: pack(t, &pb.Link{Href: "https://example.com", Text: "参考", Custom: true})},
		"img":  {Tag: 2},
	}}}
	v := &pb.Message{Chat: "demo", Id: "m", Kind: 2, Body: pack(t, &pb.Post{Title: "资料", Rich: rich})}
	m, err := message(v, Chat{})
	if err != nil || m.Content != "资料\n1. 参考(https://example.com)\n2. [图片]" {
		t.Fatal(m, err)
	}
	v.Removed = true
	m, err = message(v, Chat{})
	if err != nil || !m.Removed || m.Content != "[消息已撤回]" {
		t.Fatal(m, err)
	}
}

func BenchmarkPush(b *testing.B) {
	raw := fixture(b, "push")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := DecodeFrame(raw, "11"); err != nil {
			b.Fatal(err)
		}
	}
}

func TestRecallSelfOnly(t *testing.T) {
	calls := 0
	c := New(Account{ID: "11", CanSend: true}, func(ctx context.Context, data []byte) ([]byte, error) {
		calls++
		var packet pb.Packet
		var recall pb.RecallRequest
		if proto.Unmarshal(data, &packet) != nil || packet.Command != RecallMessage || proto.Unmarshal(packet.Payload, &recall) != nil || recall.Id != "123" {
			t.Fatal("wrong recall request")
		}
		packet.Payload = nil
		return pack(t, &packet), nil
	})
	m := im.Message{ID: "123", From: "22", Direction: "out"}
	if !errors.Is(c.Recall(t.Context(), m), ErrAccount) || calls != 0 {
		t.Fatal("wrong sender")
	}
	m.From = "11"
	if err := c.Recall(t.Context(), m); err != nil || calls != 1 {
		t.Fatal(calls, err)
	}
}

func TestHistoryIncludesPositionZero(t *testing.T) {
	var requested [][]int32
	c := New(Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Command != PullPositions {
			t.Fatalf("unexpected command %d", p.Command)
		}
		var req pb.HistoryRequest
		if err := proto.Unmarshal(p.Payload, &req); err != nil {
			t.Fatal(err)
		}
		requested = append(requested, slices.Clone(req.Positions))
		msgs := make(map[int32]*pb.Message, len(req.Positions))
		for _, pos := range req.Positions {
			msgs[pos] = &pb.Message{
				Id: "m-" + req.Chat + "-" + string(rune('0'+pos%10)), Chat: req.Chat, Sender: "22",
				Kind: 4, Position: pos, Created: int64(1000 + pos),
				Body: pack(t, &pb.Text{Text: "hello"}),
			}
			if pos >= 10 {
				msgs[pos].Id = "m-hi-" + req.Chat + "-" + string(rune('a'+pos%26))
			}
		}
		p.Command = ackCommand
		p.Payload = pack(t, &pb.History{Messages: msgs})
		return pack(t, &p), nil
	})

	// 1. Truly empty chat (Position=0, HasMessages=false, Last="") makes zero RPCs.
	emptyPage, err := c.History(t.Context(), Chat{ID: "empty", SelfID: "11", Position: 0}, "")
	if err != nil || len(emptyPage.Messages) != 0 || len(requested) != 0 {
		t.Fatalf("empty chat made RPC or failed: page=%+v err=%v req=%v", emptyPage, err, requested)
	}

	// 2. Brand-new chat with 1 message at position 0 (HasMessages=true) fetches [0].
	p0, err := c.History(t.Context(), Chat{ID: "c0", SelfID: "11", Position: 0, HasMessages: true}, "")
	if err != nil || len(p0.Messages) != 1 || p0.Messages[0].Position != 0 || p0.Next != "" {
		t.Fatalf("pos=0 chat failed: page=%+v err=%v", p0, err)
	}
	if !slices.Equal(requested[0], []int32{0}) {
		t.Fatalf("expected [0], got %v", requested[0])
	}

	// 3. Chat with 2 messages (pos 0 and 1) fetches [1, 0] and returns both in order.
	p1, err := c.History(t.Context(), Chat{ID: "c1", SelfID: "11", Position: 1, HasMessages: true}, "")
	if err != nil || len(p1.Messages) != 2 || p1.Messages[0].Position != 0 || p1.Messages[1].Position != 1 || p1.Next != "" {
		t.Fatalf("pos=1 chat failed: page=%+v err=%v", p1, err)
	}
	if !slices.Equal(requested[1], []int32{1, 0}) {
		t.Fatalf("expected [1 0], got %v", requested[1])
	}

	// 4. Chat with Position=50 paginates to Next="0", and token="0" fetches [0].
	p50, err := c.History(t.Context(), Chat{ID: "c50", SelfID: "11", Position: 50, HasMessages: true}, "")
	if err != nil || p50.Next != "0" || len(requested[2]) != 50 || requested[2][0] != 50 || requested[2][49] != 1 {
		t.Fatalf("pos=50 first page failed: next=%q err=%v reqLen=%d", p50.Next, err, len(requested[2]))
	}
	p50Last, err := c.History(t.Context(), Chat{ID: "c50", SelfID: "11", Position: 50, HasMessages: true}, "0")
	if err != nil || len(p50Last.Messages) != 1 || p50Last.Messages[0].Position != 0 || p50Last.Next != "" {
		t.Fatalf("token=0 page failed: page=%+v err=%v", p50Last, err)
	}
	if !slices.Equal(requested[3], []int32{0}) {
		t.Fatalf("expected [0] for token=0, got %v", requested[3])
	}
}
