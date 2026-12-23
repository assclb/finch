package protocol

import (
	"bytes"
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"mime/multipart"
	"net/textproto"
	"strconv"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

const uploadPartSize = 4 << 20

func (c *MediaClient) Upload(ctx context.Context, chat Chat, file im.Attachment, src io.Reader) (string, error) {
	if err := c.writable(chat); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if file.Size <= 0 || file.Size > MaxMediaBytes {
		return "", ErrMediaSize
	}
	if src == nil || file.Key != "" || strings.TrimSpace(file.Name) == "" || file.Name == "." || file.Name == ".." || strings.ContainsAny(file.Name, "/\\\x00\r\n") || strings.ContainsAny(file.MIME, "\x00\r\n") {
		return "", ErrPacket
	}
	if file.Image {
		return c.uploadImage(ctx, file, src)
	}
	return c.uploadFile(ctx, file, src)
}

// Only multipart framing is buffered. The image itself is streamed from
// the immutable draft file, so a large image never needs a second copy.
func (c *MediaClient) uploadImage(ctx context.Context, file im.Attachment, src io.Reader) (string, error) {
	var frame bytes.Buffer
	writer := multipart.NewWriter(&frame)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="image"; filename="`+strings.ReplaceAll(file.Name, `"`, `%22`)+`"`)
	mime := file.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	h.Set("Content-Type", mime)
	if _, err := writer.CreatePart(h); err != nil {
		return "", err
	}
	start := frame.Len()
	if err := writer.Close(); err != nil {
		return "", err
	}
	body := io.MultiReader(bytes.NewReader(frame.Bytes()[:start]), &sizedReader{src: src, remaining: file.Size, exact: true}, bytes.NewReader(frame.Bytes()[start:]))
	var out pb.PutFileResponse
	if err := c.post(ctx, "/api/image", writer.FormDataContentType(), body, int64(frame.Len())+file.Size, &out); err != nil {
		return "", err
	}
	if !validResource(out.Key) {
		return "", ErrPacket
	}
	return out.Key, nil
}

func (c *MediaClient) postMessage(ctx context.Context, path string, in, out proto.Message) error {
	raw, err := proto.Marshal(in)
	if err != nil {
		return err
	}
	return c.post(ctx, path, "application/x-protobuf", bytes.NewReader(raw), int64(len(raw)), out)
}

func (c *MediaClient) uploadFile(ctx context.Context, file im.Attachment, src io.Reader) (string, error) {
	create := &pb.CreateFileUploadRequest{FileType: 1, FileName: file.Name, FileSize: file.Size}
	var result pb.CreateFileUploadResponse
	if err := c.postMessage(ctx, "/upload/create", create, &result); err != nil {
		return "", err
	}
	id := result.UploadId
	if !validResource(id) {
		return "", ErrPacket
	}
	complete := &pb.CompleteFileUploadRequest{UploadId: id, FileType: 1, FileName: file.Name, Mime: file.MIME, PartToCrc32: map[uint32]uint32{}}
	buf := make([]byte, min(uploadPartSize, file.Size))
	for part, remaining := uint32(1), file.Size; remaining > 0; part++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		chunk := buf[:min(int64(len(buf)), remaining)]
		if _, err := io.ReadFull(src, chunk); err != nil {
			return "", err
		}
		remaining -= int64(len(chunk))
		checksum := crc32.ChecksumIEEE(chunk)
		var receipt pb.UploadFilePartResponse
		path := "/upload/part?upload_id=" + id + "&part_id=" + strconv.FormatUint(uint64(part), 10)
		if err := c.post(ctx, path, "application/octet-stream", bytes.NewReader(chunk), int64(len(chunk)), &receipt); err != nil {
			return "", err
		}
		if receipt.PartId != part || receipt.Crc32 == nil || receipt.GetCrc32() != checksum {
			return "", fmt.Errorf("part %d: %w", part, ErrPartChecksum)
		}
		complete.PartToCrc32[part] = checksum
	}
	if _, err := io.ReadFull(src, buf[:1]); err != io.EOF {
		return "", ErrMediaSize
	}
	var done pb.CompleteFileUploadResponse
	if err := c.postMessage(ctx, "/upload/complete", complete, &done); err != nil {
		return "", err
	}
	if done.Code == nil || done.GetCode() != 0 {
		return "", ErrPacket
	}
	return id, nil
}
