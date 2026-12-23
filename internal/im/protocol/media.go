package protocol

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"finch/internal/im"
	"google.golang.org/protobuf/proto"
)

const MaxMediaBytes int64 = 100 << 20

var (
	ErrMediaSize    = errors.New("invalid attachment length")
	ErrPartChecksum = errors.New("invalid upload part receipt")
	resourceID      = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,200}$")
)

func validResource(s string) bool {
	return s != "." && s != ".." && resourceID.MatchString(s)
}

// MediaClient adds a file service to the same IM client. Only callers
// providing a file host and HTTP transport opt into media operations.
type MediaClient struct {
	*Client
	files  http.Client
	origin string
}

func (c *Client) WithMedia(files *http.Client, origin string) (*MediaClient, error) {
	if c == nil || c.user.ID == "" || files == nil {
		return nil, ErrAccount
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, errors.New("invalid file service origin")
	}
	client := *files
	if client.Timeout == 0 {
		client.Timeout = 2 * time.Minute
	}
	if client.CheckRedirect == nil {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return &MediaClient{Client: c, files: client, origin: strings.TrimSuffix(origin, "/")}, nil
}

func (c *MediaClient) post(ctx context.Context, path, mime string, src io.Reader, size int64, out proto.Message) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+path, src)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mime)
	req.ContentLength = size
	res, err := c.files.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("media upload HTTP %d", res.StatusCode)
	}
	const maxReceipt = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxReceipt+1))
	if err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > maxReceipt || decode.Unmarshal(raw, out) != nil {
		return ErrPacket
	}
	return nil
}

func (c *MediaClient) Download(ctx context.Context, m im.Message) (io.ReadCloser, error) {
	f := m.Attachment
	if m.Removed || f == nil || !validResource(f.Key) || !validResource(m.ID) || !validID(m.ChatID) {
		return nil, ErrPacket
	}
	if f.Size < 0 || f.Size > MaxMediaBytes {
		return nil, ErrMediaSize
	}
	endpoint := c.origin + "/download/messages/" + m.ID + "/keys/" + f.Key + "?chat_id=" + url.QueryEscape(m.ChatID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	res, err := c.files.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("media download HTTP %d", res.StatusCode)
	}
	if res.ContentLength > MaxMediaBytes || f.Size > 0 && res.ContentLength >= 0 && f.Size != res.ContentLength {
		res.Body.Close()
		return nil, ErrMediaSize
	}
	limit := MaxMediaBytes
	if f.Size > 0 {
		limit = f.Size
	}
	return struct {
		io.Reader
		io.Closer
	}{&sizedReader{src: res.Body, remaining: limit, exact: f.Size > 0}, res.Body}, nil
}

// Check chunked responses as well as those with a Content-Length header.
// An unknown resource size still has a hard cap.
type sizedReader struct {
	src       io.Reader
	remaining int64
	exact     bool
}

func (r *sizedReader) Read(p []byte) (int, error) {
	n, err := r.src.Read(p[:min(int64(len(p)), r.remaining+1)])
	if int64(n) > r.remaining {
		return 0, ErrMediaSize
	}
	r.remaining -= int64(n)
	if err == io.EOF && r.exact && r.remaining != 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}
