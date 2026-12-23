package protocol

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

// HTTPExchange posts binary packets using the host's authorized HTTP client.
// The caller chooses the endpoint. This transport never imports browser state.
func HTTPExchange(client *http.Client, endpoint string) Exchange {
	return func(ctx context.Context, raw []byte) ([]byte, error) {
		if client == nil {
			return nil, ErrAccount
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-protobuf")
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("IM HTTP status %d", res.StatusCode)
		}
		return io.ReadAll(io.LimitReader(res.Body, maxPacket+1))
	}
}
