package protocol

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/proto"
)

func TestReadPushAcknowledgesAndHeats(t *testing.T) {
	raw, err := os.ReadFile("testdata/push.pb")
	if err != nil {
		t.Fatal(err)
	}
	var frame pb.Frame
	var packet pb.Packet
	if err = proto.Unmarshal(raw, &frame); err != nil {
		t.Fatal(err)
	}
	if err = proto.Unmarshal(frame.Payload, &packet); err != nil {
		t.Fatal(err)
	}
	packet.PushId = "sid-1"
	frame.Payload, err = proto.Marshal(&packet)
	if err != nil {
		t.Fatal(err)
	}
	outbound, err := proto.Marshal(&frame)
	if err != nil {
		t.Fatal(err)
	}

	acks := make(chan *pb.Packet, 1)
	heat := make(chan struct{}, 1)
	server := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		if websocket.Message.Send(ws, outbound) != nil {
			return
		}
		for {
			var incoming []byte
			if websocket.Message.Receive(ws, &incoming) != nil {
				return
			}
			value, err := parseFrame(incoming)
			if err != nil || value == nil {
				continue
			}
			switch value.Command {
			case 4:
				select {
				case heat <- struct{}{}:
				default:
				}
			case 1:
				select {
				case acks <- value:
				default:
				}
			}
		}
	}))
	defer server.Close()
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(server.URL, "http"), "", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := New(Account{ID: "11"}, func(context.Context, []byte) ([]byte, error) { return nil, ErrPacket })
	client.heartbeat = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- client.ReadPush(ctx, ws, func([]im.Message) error { return nil })
	}()
	select {
	case ack := <-acks:
		if ack.PushId != "sid-1" || ack.Command != 1 || string(ack.Payload) != "\x08\x00" {
			t.Fatalf("ack = %+v", ack)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no ack")
	}
	select {
	case <-heat:
	case <-time.After(3 * time.Second):
		t.Fatal("no heartbeat")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not stop")
	}
}

func TestEncodeFrameRoundTrip(t *testing.T) {
	packet := &pb.Packet{PushId: "sid", Command: 1, PayloadType: 1, Payload: []byte{8, 0}}
	raw, err := encodeFrame(packet, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	var frame pb.Frame
	if err = proto.Unmarshal(raw, &frame); err != nil {
		t.Fatal(err)
	}
	if len(frame.Payload) == 0 {
		t.Fatalf("frame payload=%d", len(frame.Payload))
	}
	var got pb.Packet
	if err = proto.Unmarshal(frame.Payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.PushId != "sid" || got.Command != 1 {
		t.Fatalf("packet sid=%q command=%d", got.PushId, got.Command)
	}
}

func TestReadPushDetectsSilentHalfOpenSocket(t *testing.T) {
	// 1. A silent server that accepts heartbeats without replying must trip readTimeout.
	silent := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		for {
			var incoming []byte
			if websocket.Message.Receive(ws, &incoming) != nil {
				return
			}
		}
	}))
	defer silent.Close()

	ws, err := websocket.Dial("ws"+strings.TrimPrefix(silent.URL, "http"), "", silent.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := New(Account{ID: "11"}, func(context.Context, []byte) ([]byte, error) { return nil, ErrPacket })
	client.heartbeat = 25 * time.Millisecond
	client.readTimeout = 90 * time.Millisecond

	start := time.Now()
	err = client.ReadPush(t.Context(), ws, func([]im.Message) error { return nil })
	if err == nil {
		t.Fatal("expected read timeout error on silent half-open socket")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("half-open socket took too long to time out: %v", time.Since(start))
	}

	// 2. When the server echoes heartbeat replies (like Feishu Frontier cmd=200),
	// the stream stays alive cleanly beyond readTimeout.
	pong, err := encodeFrame(&pb.Packet{Command: 200, PayloadType: 1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	alive := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		for {
			var incoming []byte
			if websocket.Message.Receive(ws, &incoming) != nil {
				return
			}
			_ = websocket.Message.Send(ws, pong)
		}
	}))
	defer alive.Close()

	ws2, err := websocket.Dial("ws"+strings.TrimPrefix(alive.URL, "http"), "", alive.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 220*time.Millisecond)
	defer cancel()
	err = client.ReadPush(ctx, ws2, func([]im.Message) error { return nil })
	if err != context.DeadlineExceeded {
		t.Fatalf("expected healthy pong stream to survive until ctx cancel, got %v", err)
	}
}
