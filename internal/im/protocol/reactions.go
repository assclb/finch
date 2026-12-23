package protocol

import (
	"context"
	"errors"
	"slices"
	"time"

	"finch/internal/im/protocol/pb"
)

const (
	PullReactions = 24
	PushReactions = 27
)

type Reaction struct {
	Kind   string
	Count  int
	Mine   bool
	People []string
}

func (c *Client) Reactions(ctx context.Context, chat Chat, ids []string) (map[string][]Reaction, error) {
	if c.user.ID == "" || chat.SelfID != c.user.ID || chat.ID == "" {
		return nil, ErrAccount
	}
	if len(ids) == 0 || len(ids) > 50 {
		return nil, ErrPacket
	}
	result := make(map[string][]Reaction, len(ids))
	for _, id := range ids {
		if !validID(id) {
			return nil, ErrPacket
		}
	}
	var rows pb.ReactionList
	if err := c.call(ctx, PullReactions, &pb.ReactionQuery{Ids: ids, Users: true, Chatters: true}, &rows); err != nil {
		return nil, err
	}
	type key struct{ id, kind string }
	mine := map[key]bool{}
	for _, r := range rows.Mine {
		if r != nil && (r.User == "" || r.User == c.user.ID) {
			mine[key{r.Id, r.Type}] = !r.Cancelled
		}
	}
	for _, row := range rows.Messages {
		if row == nil || !slices.Contains(ids, row.Id) {
			continue
		}
		// Missing and explicitly empty rows differ when confirming removal.
		if _, ok := result[row.Id]; !ok {
			result[row.Id] = nil
		}
		for _, g := range row.Groups {
			if g == nil || g.Type == "" || len(g.Type) > 64 || g.Count < 0 {
				continue
			}
			people := g.Chatters
			if len(people) == 0 {
				people = g.Users
			}
			count := max(int(g.Count), len(people))
			if count == 0 {
				continue
			}
			self, known := mine[key{row.Id, g.Type}]
			if !known {
				self = slices.Contains(g.Chatters, c.user.ID) || slices.Contains(g.Users, c.user.ID)
			}
			result[row.Id] = append(result[row.Id], Reaction{Kind: g.Type, Count: count, Mine: self, People: slices.Clone(people[:min(len(people), 6)])})
		}
	}
	return result, nil
}

var (
	errReactionAck         = errors.New("reaction acknowledged without result")
	ErrReactionUnconfirmed = errors.New("回应状态尚未确认")
)

// IsReactionWrite identifies writes where a generic acknowledgement
// requires an independent, message-specific read before reporting success.
func IsReactionWrite(cmd int32) bool { return cmd == PutReaction || cmd == DeleteReaction }

// Read only the affected message. A push and its corresponding read model
// can reach the client in either order. Never retry the write.
func (c *Client) confirmReaction(ctx context.Context, chat Chat, id, kind string, remove bool) error {
	for _, delay := range []time.Duration{0, 180 * time.Millisecond, 500 * time.Millisecond} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return errors.Join(ErrReactionUnconfirmed, ctx.Err())
			case <-time.After(delay):
			}
		}
		result, err := c.Reactions(ctx, chat, []string{id})
		if err != nil {
			return errors.Join(ErrReactionUnconfirmed, err)
		}
		groups, found := result[id]
		if !found {
			continue
		}
		mine := slices.ContainsFunc(groups, func(r Reaction) bool { return r.Kind == kind && r.Mine })
		if mine != remove {
			return nil
		}
	}
	return ErrReactionUnconfirmed
}
