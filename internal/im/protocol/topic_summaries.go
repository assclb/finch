package protocol

import (
	"context"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

type TopicSummary struct {
	Count   int
	Last    int32
	Replies []im.Message
}

// TopicSummaries only accepts roots already returned for this chat.
func (c *Client) TopicSummaries(ctx context.Context, chat Chat, roots map[string]string) (map[string]TopicSummary, error) {
	if chat.SelfID != c.user.ID || chat.ID == "" {
		return nil, ErrAccount
	}
	if len(roots) == 0 || len(roots) > 50 {
		return nil, ErrPacket
	}
	req := &pb.TopicSummariesRequest{LastMessageCount: 5}
	for id, root := range roots {
		if id == "" || root == "" || id == "0" {
			return nil, ErrPacket
		}
		req.ThreadIds = append(req.ThreadIds, id)
	}
	var resp pb.TopicSummariesResponse
	if err := c.call(ctx, PullTopicSummaries, req, &resp); err != nil {
		return nil, err
	}
	result := make(map[string]TopicSummary)
	for tid, root := range roots {
		info := resp.Threads[tid]
		if info == nil || info.Id != "" && info.Id != tid || info.Chat != "" && info.Chat != chat.ID || info.Root != "" && info.Root != root {
			continue
		}
		summary := TopicSummary{Count: int(info.ReplyCount), Last: info.LastPosition}
		var replies []*pb.Message
		if excerpt := resp.Excerpts[tid]; excerpt != nil {
			if excerpt.Root != nil && excerpt.Root.Id != root {
				continue
			}
			replies = excerpt.Replies
		}
		if len(replies) == 0 && resp.LastReplies[tid] != nil {
			replies = []*pb.Message{resp.LastReplies[tid]}
		}
		for _, v := range replies {
			if v == nil || v.Id == root || v.Thread != "" && v.Thread != tid {
				continue
			}
			if v.Thread == "" && info.Root == root {
				v.Thread = tid
			}
			if (info.Root == root || v.Thread == tid) && (v.Root == "" || v.Root == "0" || v.Root == tid) {
				v.Root = root
			}
			if v.Root != root {
				continue
			}
			m, err := threadReply(v, chat)
			if err != nil {
				// A malformed preview must not discard the other threads on this page.
				continue
			}
			summary.Replies = append(summary.Replies, m)
		}
		result[root] = summary
	}
	return result, nil
}
