package desktop

import (
	"bytes"
	"context"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/proto"
)

// Two independent desktop instances. HTTP transports the file bytes and
// Protobuf packets. Only a WebSocket push informs the receiver of the keys.
func TestWireMediaBetweenWindows(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	image, err := sampleCover()
	if err != nil {
		t.Fatal(err)
	}
	doc := []byte("封面导出说明\n960 × 612")
	name := "设计说明.txt"
	pushes := make(chan []byte, 4)
	mux := http.NewServeMux()
	mux.Handle("/stream", websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		for {
			select {
			case raw := <-pushes:
				if websocket.Message.Send(ws, raw) != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}))
	var mu sync.Mutex
	objects := map[string][]byte{}
	var firstCID string
	uploads, posted := 0, 0
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		reply := func(m proto.Message) {
			data, e := proto.Marshal(m)
			if e != nil {
				t.Error(e)
			}
			w.Write(data)
		}
		read := func(m proto.Message) bool {
			data, e := io.ReadAll(r.Body)
			if e != nil || proto.Unmarshal(data, m) != nil {
				t.Error("invalid protobuf")
				return false
			}
			return true
		}
		switch r.URL.Path {
		case "/api/image":
			uploads++
			mr, e := r.MultipartReader()
			if e != nil {
				t.Error(e)
				return
			}
			part, e := mr.NextPart()
			if e != nil {
				t.Error(e)
				return
			}
			b, e := io.ReadAll(part)
			if e != nil || !bytes.Equal(b, image) || part.FileName() != "截图.png" || part.FormName() != "image" || part.Header.Get("Content-Type") != "image/png" || r.ContentLength <= int64(len(image)) {
				t.Error("bad multipart image")
				return
			}
			if _, e := mr.NextPart(); e != io.EOF {
				t.Error("extra part")
				return
			}
			objects["photo"] = b
			reply(&pb.PutFileResponse{Key: "photo"})
		case "/upload/create":
			var create pb.CreateFileUploadRequest
			if !read(&create) || create.FileName != name || create.FileSize != int64(len(doc)) {
				t.Error("wrong file")
				return
			}
			reply(&pb.CreateFileUploadResponse{UploadId: "doc"})
		case "/upload/part":
			b, e := io.ReadAll(r.Body)
			if e != nil || !bytes.Equal(b, doc) {
				t.Error("file content mismatch")
				return
			}
			objects["doc"] = b
			reply(&pb.UploadFilePartResponse{PartId: 1, Crc32: proto.Uint32(crc32.ChecksumIEEE(b))})
		case "/upload/complete":
			var done pb.CompleteFileUploadRequest
			if !read(&done) || done.UploadId != "doc" || done.PartToCrc32[1] != crc32.ChecksumIEEE(doc) {
				t.Error("file checksum")
				return
			}
			reply(&pb.CompleteFileUploadResponse{Code: proto.Int32(0)})
		case "/im":
			var packet pb.Packet
			if !read(&packet) {
				return
			}
			var result proto.Message
			switch packet.Command {
			case protocol.PullReaderStates:
				result = &pb.ReaderStates{}
			case protocol.PullReactions:
				result = &pb.ReactionList{}
			case protocol.PullShortcuts:
				result = &pb.ShortcutsResponse{Version: 1}
			case protocol.PullFeed:
				result = &pb.Feed{Chats: map[string]*pb.Conversation{"demo": {Id: "demo", Name: "传输测试", Type: im.Direct}}, Cards: []*pb.Entry{{Id: "demo", Type: 1}}}
			case 46:
				result = &pb.MemberResponse{}
			case protocol.PutMessage:
				var req pb.Send
				if proto.Unmarshal(packet.Payload, &req) != nil || req.Chat != "demo" || req.Cid == "" {
					t.Error("invalid post")
					return
				}
				if firstCID == "" {
					firstCID = req.Cid
					http.Error(w, "retry", http.StatusServiceUnavailable)
					return
				}
				var body proto.Message
				var key string
				switch req.Kind {
				case im.ImageMessage:
					key = req.Content.ImageKey
					if firstCID != req.Cid || key != "photo" {
						t.Error("retry changed message ID or image key")
						return
					}
					body = &pb.ImageBody{Image: &pb.AvatarSet{ImageKey: key, Original: &pb.Avatar{}}, OriginSize: uint64(len(objects[key]))}
				case im.FileMessage:
					key = req.Content.FileKey
					if key != "doc" || req.Content.FileName != name {
						t.Error("bad file post")
						return
					}
					body = &pb.Attachment{Key: key, Name: name, Size: int64(len(objects[key])), Mime: req.Content.FileMime}
				case 4:
					key = "caption"
					body = &pb.Text{Rich: req.Content.Rich}
				default:
					t.Error("unexpected type")
					return
				}
				posted++
				raw, _ := proto.Marshal(body)
				m := &pb.Message{Id: "m-" + key, Chat: "demo", ChatType: im.Direct, Position: int32(posted), Created: time.Now().Unix(), Cid: req.Cid, Kind: req.Kind, Body: raw, Sender: "11"}
				frame, e := testPushFrame(m)
				if e != nil {
					t.Error(e)
					return
				}
				pushes <- frame
				result = &pb.Receipt{Message: m}
			default:
				t.Error("unexpected IM command", packet.Command)
				return
			}
			packet.Payload, _ = proto.Marshal(result)
			reply(&packet)
		case "/download/messages/m-photo/keys/photo", "/download/messages/m-doc/keys/doc":
			if r.URL.Query().Get("chat_id") != "demo" {
				t.Error("incorrect download chat")
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(objects[filepath.Base(r.URL.Path)])
		default:
			t.Error("unexpected request", r.URL)
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/stream", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	newClient := func(id string, send bool) *protocol.MediaClient {
		cli := protocol.New(protocol.Account{ID: id, Name: "测试账号", CanSend: send}, protocol.HTTPExchange(srv.Client(), srv.URL+"/im"))
		c, e := cli.WithMedia(srv.Client(), srv.URL)
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	receiver := NewSession(ctx, db, newClient("22", false), ws)
	defer receiver.CloseMedia()
	win := ui.NewTester(receiver.View, 850, 600)
	waitJobs(t, receiver, win, 0)
	sender, out := connected(t, newClient("11", true))
	defer sender.CloseMedia()
	waitJobs(t, sender, out, 0)
	if receiver.canAttach() || !sender.canAttach() {
		t.Fatal("incorrect permissions")
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, doc, 0600); err != nil {
		t.Fatal(err)
	}
	sender.attach(nil, image, false)
	mediaIdle(t, sender, out)
	sender.attach([]string{path}, nil, true)
	mediaIdle(t, sender, out)
	p := sender.people["demo"]
	p.draft = "封面和尺寸见附件"
	out.Frame()
	click(t, out, "发送")
	waitJobs(t, sender, out, 0)
	if len(p.attachments) != 2 || sender.live.inbox["demo"].warning == "" {
		t.Fatal("failed receipt lost draft")
	}
	click(t, out, "发送")
	waitJobs(t, sender, out, 0)
	if len(p.attachments) != 0 || p.draft != "" || len(sender.chat.messages) != 3 {
		t.Fatal("queue", len(sender.chat.messages), sender.live.inbox["demo"].warning)
	}
	mu.Lock()
	count := uploads
	mu.Unlock()
	if count != 1 {
		t.Fatal("duplicate upload", count)
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(receiver.chat.messages) < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		win.Frame()
	}
	waitJobs(t, receiver, win, 0)
	if len(receiver.chat.messages) != 3 || receiver.chat.messages[2].Content != "封面和尺寸见附件" {
		t.Fatal("receiver", len(receiver.chat.messages), receiver.problem)
	}
	mediaIdle(t, receiver, win)
	picture := receiver.asset(receiver.chat.messages[0])
	if picture == nil || receiver.display.asset != nil || receiver.asset(receiver.chat.messages[1]) != nil || receiver.media.used != int64(len(image)) {
		t.Fatal("only the image should download automatically")
	}
	snapshot(t, win, "wire-inbox")
	for i, want := range [][]byte{image, doc} {
		message := receiver.chat.messages[i]
		if i == 0 {
			click(t, win, "查看图片 "+picture.ref.Name)
		} else {
			click(t, win, "会话附件")
			snapshot(t, win, "wire-library")
			click(t, win, "下载附件 "+message.ID)
		}
		mediaIdle(t, receiver, win)
		f := receiver.display.asset
		if f == nil || f.ref.Image != (i == 0) || i == 0 && receiver.display.bitmap == nil {
			t.Fatal("bad download", i)
		}
		got, e := os.ReadFile(f.path)
		if e != nil || !bytes.Equal(got, want) {
			t.Fatal("downloaded content mismatch", i, e)
		}
		receiver.closeViewer()
		win.Frame()
	}
	click(t, win, "关闭面板")
	snapshot(t, win, "wire-received")
}

func testPushFrame(m *pb.Message) ([]byte, error) {
	push, err := proto.Marshal(&pb.Push{Messages: map[string]*pb.Message{m.Id: m}})
	if err != nil {
		return nil, err
	}
	packet, err := proto.Marshal(&pb.Packet{Command: protocol.PushMessages, PayloadType: 1, Payload: push})
	if err != nil {
		return nil, err
	}
	return proto.Marshal(&pb.Frame{Payload: packet})
}
