package desktop

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/proto"
)

func TestStreamToWindow(t *testing.T) {
	read := func(name string) []byte {
		data, err := os.ReadFile("../im/protocol/testdata/" + name + ".pb")
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	inbox := read("feed")
	frame := read("push")
	client := protocol.New(protocol.Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		switch p.Command {
		case protocol.PullFeed:
			p.Payload = inbox
		case protocol.PullPositions:
			p.Payload = nil
		default:
			return nil, protocol.ErrPacket
		}
		return proto.Marshal(&p)
	})
	queue := make(chan []byte, 8)
	done := make(chan struct{})
	server := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		for {
			select {
			case raw := <-queue:
				if websocket.Message.Send(ws, raw) != nil {
					return
				}
			case <-done:
				return
			}
		}
	}))
	defer server.Close()
	defer close(done)
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(server.URL, "http"), "", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := NewSession(ctx, db, client, ws)
	tt := ui.NewTester(a.View, 1050, 730)
	waitJobs(t, a, tt, 0)
	if a.active != "demo" || len(a.chat.messages) != 0 {
		t.Fatal("incorrect initial state")
	}
	deliver := func(data []byte) {
		t.Helper()
		queue <- data
		deadline := time.Now().Add(3 * time.Second)
		for len(a.live.pushes) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("push timeout")
			}
			time.Sleep(time.Millisecond)
		}
		tt.Frame()
	}
	deliver(frame)
	deliver(frame)
	if len(a.chat.messages) != 2 || !tt.HasText("下午见") || !a.chat.messages[0].Mentioned || a.chat.messages[1].Direction != "out" {
		t.Fatal(a.chat.messages)
	}
	pack := func(m proto.Message) []byte {
		b, e := proto.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	latest := a.chat.messages[1]
	tombstone := &pb.Message{Id: latest.ID, Chat: latest.ChatID, Position: int32(latest.Position), Created: latest.Created, Removed: true}
	data := pack(&pb.Push{Messages: map[string]*pb.Message{"k": tombstone}})
	packet := pack(&pb.Packet{Command: protocol.PushMessages, PayloadType: 1, Payload: data})
	deliver(pack(&pb.Frame{Payload: packet}))
	deliver(frame)
	if len(a.chat.messages) != 2 || !tt.HasText("[消息已撤回]") || !a.chats[0].Last.Removed || tt.HasText("下午见") {
		t.Fatal("stale frame restored removed message")
	}
	ws.Close()
	deadline := time.Now().Add(3 * time.Second)
	for a.live.problem == "" {
		if time.Now().After(deadline) {
			t.Fatal("disconnect not surfaced")
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
}
