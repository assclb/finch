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
