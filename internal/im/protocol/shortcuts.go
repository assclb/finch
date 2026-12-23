package protocol

import (
	"context"
	"finch/internal/im/protocol/pb"
)

// Shortcuts returns chat shortcuts only, in feed order. A partial refresh
// must never replace the last complete snapshot.
func (c *Client) Shortcuts(ctx context.Context) ([]string, error) {
	req := &pb.ShortcutsRequest{Count: 100}
	seen := map[string]bool{}
	var ids []string
	for page := 0; page < 10; page++ {
		var resp pb.ShortcutsResponse
		if err := c.call(ctx, PullShortcuts, req, &resp); err != nil {
			return nil, err
		}
		if page > 0 && resp.Version != req.Version {
			return nil, ErrPacket
		}
		for _, v := range resp.Shortcuts {
			if v == nil || v.Id == "" || v.Type <= 0 {
				return nil, ErrPacket
			}
			if v.Type != 1 || seen[v.Id] {
				continue
			}
			seen[v.Id] = true
			ids = append(ids, v.Id)
		}
		if !resp.HasMore {
			return ids, nil
		}
		if len(resp.Shortcuts) == 0 {
			return nil, ErrPacket
		}
		pos := resp.Shortcuts[len(resp.Shortcuts)-1].Position
		if pos == req.Position {
			return nil, ErrPacket
		}
		req.Position, req.Version = pos, resp.Version
	}
	return nil, ErrPacket
}
