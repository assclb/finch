package account

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"finch/internal/desktop"
	"finch/internal/im/protocol/pb"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/proto"
)

func textBody(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := proto.Marshal(&pb.Text{Text: value})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func testMessage(t *testing.T, id, text string, position int32, created int64) *pb.Message {
	return &pb.Message{Id: id, Chat: "c1", ChatType: 1, Kind: 4, Sender: "u1", Created: created, Position: position, Body: textBody(t, text)}
}

// TestLiveSessionToWindow proves that the browser-grade transport, the
// protocol client and the desktop window meet: a fake gateway serves the feed
// and history, a fake stream pushes one message, and typing in the UI sends
// one message back through the same gateway.
func TestLiveSessionToWindow(t *testing.T) {
	now := time.Now().Unix()
	feed := &pb.Feed{
		Chats:    map[string]*pb.Conversation{"c1": {Id: "c1", Type: 1, Name: "测试会话", Latest: "m1", Position: 2, Members: 1}},
		Messages: map[string]*pb.Message{"m1": testMessage(t, "m1", "你好", 2, now)},
		Cards:    []*pb.Entry{{Id: "c1", Type: 1}},
	}
	history := &pb.History{Messages: map[int32]*pb.Message{
		1: testMessage(t, "m0", "更早", 1, now-10),
		2: testMessage(t, "m1", "你好", 2, now),
	}}
	sent := make(chan *pb.Send, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/suite/passport/frontier_ticket/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ticket":"ticket-1"}`)
	})
	mux.HandleFunc("/im/gateway/", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var request pb.Packet
		if err := proto.Unmarshal(raw, &request); err != nil {
			t.Errorf("request: %v", err)
			return
		}
		var payload []byte
		switch request.Command {
		case 12:
			payload, _ = proto.Marshal(&pb.ReaderStates{States: map[string]*pb.ReaderState{"m4": {Read: proto.Int32(2), Unread: proto.Int32(0)}}})
		case 24:
			payload, _ = proto.Marshal(&pb.ReactionList{})
		case 1103:
			payload, _ = proto.Marshal(&pb.ShortcutsResponse{Version: 1})
		case 1000:
			payload, _ = proto.Marshal(feed)
		case 43:
			payload, _ = proto.Marshal(history)
		case 46:
			payload, _ = proto.Marshal(&pb.MemberResponse{})
		case 5:
			var post pb.Send
			if proto.Unmarshal(request.Payload, &post) != nil {
				t.Errorf("send packet")
				return
			}
			sent <- &post
			body, _ := proto.Marshal(&pb.Text{Text: post.Content.GetRich().GetPlain()})
			payload, _ = proto.Marshal(&pb.Receipt{Message: &pb.Message{Id: "m4", Cid: post.Cid, Chat: post.Chat, ChatType: 1,
				Kind: 4, Sender: "u3", Created: now, Position: 4, Body: body}})
		default:
			t.Errorf("unexpected command %d", request.Command)
			return
		}
		responseCommand := request.Command
		if responseCommand == 1000 || responseCommand == 43 || responseCommand == 5 {
			responseCommand = 1 // The ACK contains the actual response, including the message CID on send.
		}
		response, _ := proto.Marshal(&pb.Packet{Cid: request.Cid, Command: responseCommand, PayloadType: 1, Payload: payload})
		w.Write(response)
	})
	mux.Handle("/stream", websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		push := &pb.Push{Messages: map[string]*pb.Message{"m3": testMessage(t, "m3", "推送到达", 3, now+1)}}
		payload, _ := proto.Marshal(push)
		packet, _ := proto.Marshal(&pb.Packet{Command: 6, PayloadType: 1, PushId: "sid-3", Payload: payload})
		frame, _ := proto.Marshal(&pb.Frame{Payload: packet})
		_ = websocket.Message.Send(ws, frame)
		// Keep the stream open for the ack and heartbeat.
		var discard []byte
		_ = websocket.Message.Receive(ws, &discard)
		time.Sleep(100 * time.Millisecond)
	}))
	server := httptest.NewServer(mux)
	defer server.Close()

	region := testRegion(server.URL)
	region.WSBase = "ws" + strings.TrimPrefix(server.URL, "http") + "/stream"
	creds := &Credentials{Region: "test", Cookies: map[string]string{"session": "s1"}, DeviceID: "d1", AppKey: "k1", UserID: "u3", UserName: "我"}
	session, err := Open(region, creds)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	app := desktop.NewReconnectingSession(ctx, db, session.Client, session.Dial)
	var report string
	app.ReportInbox = func(r desktop.InboxReport) error { report = r.String(); return nil }
	tt := ui.NewTester(app.View, 1050, 730)
	waitFor := func(check func() bool, message string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if check() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal(message)
	}
	waitFor(func() bool { return tt.HasText("测试会话") && tt.HasText("你好") }, "inbox or history did not arrive")
	if !strings.Contains(report, "stage=complete result=ok") || !strings.Contains(report, "http=200") {
		t.Errorf("missing HTTP response status: %s", report)
	}
	waitFor(func() bool { return tt.HasText("推送到达") }, "push did not reach the window")

	if err := tt.Click("输入消息"); err != nil {
		t.Fatal(err)
	}
	tt.Type("我发出的")
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	select {
	case post := <-sent:
		if post.Chat != "c1" || post.Content.GetRich().GetPlain() != "我发出的" {
			t.Fatalf("send = %+v", post)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("send did not reach the gateway")
	}
	waitFor(func() bool {
		m, err := db.Get("c1", "m4")
		return err == nil && m.Content == "我发出的" && tt.HasText("我发出的") && !tt.HasText("待确认")
	}, "gateway did not confirm the outgoing message")
}
