package protocol

import (
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

// Both ends stream data. Allocation counts include the loopback server,
// but not image decoding, the desktop renderer, or the Go runtime's RSS.
type zeroStream struct{}

func (zeroStream) Read(buf []byte) (int, error) { clear(buf); return len(buf), nil }

func BenchmarkMediaUpload(b *testing.B) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response proto.Message
		switch r.URL.Path {
		case "/api/image":
			reader, err := r.MultipartReader()
			if err != nil {
				b.Error(err)
				return
			}
			part, err := reader.NextPart()
			if err != nil {
				b.Error(err)
				return
			}
			if _, err = io.Copy(io.Discard, part); err != nil {
				b.Error(err)
				return
			}
			response = &pb.PutFileResponse{Key: "picture"}
		case "/upload/create":
			response = &pb.CreateFileUploadResponse{UploadId: "file"}
		case "/upload/part":
			n, _ := strconv.Atoi(r.URL.Query().Get("part_id"))
			digest := crc32.NewIEEE()
			if _, err := io.Copy(digest, r.Body); err != nil {
				b.Error(err)
				return
			}
			response = &pb.UploadFilePartResponse{PartId: uint32(n), Crc32: proto.Uint32(digest.Sum32())}
		case "/upload/complete":
			response = &pb.CompleteFileUploadResponse{Code: proto.Int32(0)}
		}
		wire, _ := proto.Marshal(response)
		w.Write(wire)
	}))
	defer server.Close()
	client, err := New(Account{ID: "x", CanSend: true}, nil).WithMedia(server.Client(), server.URL)
	if err != nil {
		b.Fatal(err)
	}
	for _, image := range []bool{true, false} {
		for _, mib := range []int64{4, 32} {
			b.Run(fmt.Sprintf("image=%t/%dMiB", image, mib), func(b *testing.B) {
				size := mib << 20
				f := im.Attachment{Name: "sample.bin", Image: image, Size: size}
				b.ReportAllocs()
				b.SetBytes(size)
				for b.Loop() {
					if _, err := client.Upload(b.Context(), Chat{ID: "c", SelfID: "x"}, f, io.LimitReader(zeroStream{}, size)); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
