package protocol

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

// Independently serialized with the pinned lark.pan descriptors.
func TestFileServiceWire(t *testing.T) {
	for _, tc := range []struct {
		wire  string
		value proto.Message
	}{
		{"0a08696d672d64656d6f", &pb.PutFileResponse{Key: "img-demo"}},
		{"18012a0ae696b9e6a1882e7478743008", &pb.CreateFileUploadRequest{FileType: 1, FileName: "方案.txt", FileSize: 8}},
		{"0a0966696c655f64656d6f", &pb.CreateFileUploadResponse{UploadId: "file_demo"}},
		{"08011000", &pb.UploadFilePartResponse{PartId: 1, Crc32: proto.Uint32(0)}},
		{"080110ef9bafcd08", &pb.UploadFilePartResponse{PartId: 1, Crc32: proto.Uint32(0x89abcdef)}},
		{"0a0966696c655f64656d6f10011a08080110ef9bafcd08220ae696b9e6a1882e7478742a0a746578742f706c61696e", &pb.CompleteFileUploadRequest{UploadId: "file_demo", FileType: 1, PartToCrc32: map[uint32]uint32{1: 0x89abcdef}, FileName: "方案.txt", Mime: "text/plain"}},
		{"0800", &pb.CompleteFileUploadResponse{Code: proto.Int32(0)}},
	} {
		raw, err := proto.Marshal(tc.value)
		if err != nil || hex.EncodeToString(raw) != tc.wire {
			t.Fatalf("%T %x %v", tc.value, raw, err)
		}
	}
}

func testMedia(t *testing.T, handler http.HandlerFunc) *MediaClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := New(Account{ID: "self", CanSend: true}, nil).WithMedia(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFileParts(t *testing.T) {
	data := bytes.Repeat([]byte("abc"), uploadPartSize/3+2)
	file := im.Attachment{Name: "方案.txt", Size: int64(len(data)), MIME: "text/plain"}
	for _, fault := range []string{"ok", "index", "crc", "complete", "empty", "cancel"} {
		t.Run(fault, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var parts, completed atomic.Int32
			c := testMedia(t, func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil || r.Method != "POST" {
					t.Error("read", err)
					return
				}
				var reply proto.Message
				switch r.URL.Path {
				case "/upload/create":
					var req pb.CreateFileUploadRequest
					if proto.Unmarshal(raw, &req) != nil || req.FileSize != file.Size || req.FileName != file.Name || req.FileType != 1 {
						t.Error("wrong create")
					}
					reply = &pb.CreateFileUploadResponse{UploadId: "key"}
				case "/upload/part":
					part := int(parts.Add(1))
					q := r.URL.Query()
					if part > 2 || q.Get("upload_id") != "key" || q.Get("part_id") != strconv.Itoa(part) || !bytes.Equal(raw, data[(part-1)*uploadPartSize:min(len(data), part*uploadPartSize)]) {
						t.Error("bad chunk")
						return
					}
					sum := crc32.ChecksumIEEE(raw)
					switch fault {
					case "index":
						part++
					case "crc":
						sum++
					case "cancel":
						cancel()
						return
					}
					reply = &pb.UploadFilePartResponse{PartId: uint32(part), Crc32: &sum}
				case "/upload/complete":
					completed.Add(1)
					var req pb.CompleteFileUploadRequest
					if proto.Unmarshal(raw, &req) != nil || req.UploadId != "key" || req.FileName != file.Name || req.Mime != file.MIME || len(req.PartToCrc32) != 2 || req.PartToCrc32[1] != crc32.ChecksumIEEE(data[:uploadPartSize]) || req.PartToCrc32[2] != crc32.ChecksumIEEE(data[uploadPartSize:]) {
						t.Error("bad finish")
					}
					if fault == "empty" {
						return
					}
					code := int32(0)
					if fault == "complete" {
						code = 7
					}
					reply = &pb.CompleteFileUploadResponse{Code: &code}
				default:
					t.Error("wrong path")
					return
				}
				buf, _ := proto.Marshal(reply)
				w.Write(buf)
			})
			key, err := c.Upload(ctx, Chat{ID: "chat", SelfID: "self"}, file, bytes.NewReader(data))
			switch fault {
			case "ok":
				if err != nil || key != "key" || parts.Load() != 2 || completed.Load() != 1 {
					t.Fatal(key, err)
				}
			case "crc", "index":
				if !errors.Is(err, ErrPartChecksum) || completed.Load() != 0 || parts.Load() != 1 {
					t.Fatal(err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) || completed.Load() != 0 {
					t.Fatal(err)
				}
			default:
				if err == nil || key != "" {
					t.Fatal("bad receipt accepted")
				}
			}
		})
	}
}

func TestMediaBounds(t *testing.T) {
	c := testMedia(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request", r.URL) })
	f := im.Attachment{Name: "thing", Size: 4}
	chat := Chat{ID: "chat", SelfID: "self"}
	for _, size := range []int64{0, -1, MaxMediaBytes + 1} {
		f.Size = size
		if _, err := c.Upload(t.Context(), chat, f, strings.NewReader("abc")); !errors.Is(err, ErrMediaSize) {
			t.Fatal(size, err)
		}
	}
	for _, key := range []string{"", "..", "dir/key", "x?y", "a#b"} {
		f.Key = key
		if _, err := c.Download(t.Context(), im.Message{ChatID: "chat", ID: "m", Attachment: &f}); !errors.Is(err, ErrPacket) {
			t.Fatal(key, err)
		}
	}
	c.Client = New(Account{ID: "self"}, nil)
	if _, err := c.Upload(t.Context(), chat, f, strings.NewReader("")); !errors.Is(err, ErrReadOnly) {
		t.Fatal(err)
	}
}

func TestDownloadLengths(t *testing.T) {
	for _, tc := range []struct {
		size    int64
		chunked bool
		fail    bool
	}{{0, true, false}, {3, true, false}, {2, true, true}, {4, true, true}, {4, false, true}} {
		c := testMedia(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/download/messages/m/keys/k" || r.URL.Query().Get("chat_id") != "room+1" || r.Method != "GET" {
				t.Error("wrong resource")
			}
			if tc.chunked {
				w.(http.Flusher).Flush()
			}
			io.WriteString(w, "abc")
		})
		body, err := c.Download(t.Context(), im.Message{ID: "m", ChatID: "room+1", Attachment: &im.Attachment{Key: "k", Size: tc.size}})
		if err == nil {
			var got []byte
			got, err = io.ReadAll(body)
			body.Close()
			if err == nil && string(got) != "abc" {
				t.Fatal("content changed")
			}
		}
		if (err != nil) != tc.fail {
			t.Fatal(tc, err)
		}
	}
}
