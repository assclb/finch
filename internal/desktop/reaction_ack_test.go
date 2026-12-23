package desktop

import (
	"context"
	"finch/internal/im/protocol"
	"testing"
)

type pendingReactionFeed struct {
	emojiFeed
	writes    int
	confirmed bool
}

func (s *pendingReactionFeed) React(context.Context, protocol.Chat, string, string, bool) error {
	s.writes++
	return protocol.ErrReactionUnconfirmed
}
func (s *pendingReactionFeed) Reactions(ctx context.Context, c protocol.Chat, ids []string) (map[string][]protocol.Reaction, error) {
	return map[string][]protocol.Reaction{"dog": {{Kind: "OnIt", Count: 1, Mine: s.confirmed}, {Kind: "OK", Count: 1, Mine: true}}}, nil
}
func TestReactionSettlesAfterPush(t *testing.T) {
	f := &pendingReactionFeed{}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[len(a.chat.messages)-1]
	a.react(m, "OnIt")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("回应尚未确认，请刷新查看") || a.reacted(m, "OnIt") || !a.reacted(m, "OK") {
		t.Fatal("incorrect result while uncertain")
	}
	f.confirmed = true
	a.chat.responses.invalidate(m.ID)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if a.live.updates[ref(m)] != nil || !a.reacted(m, "OnIt") || !a.reacted(m, "OK") || f.writes != 1 {
		t.Fatal("late confirmation lost")
	}
}
