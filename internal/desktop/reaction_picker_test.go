package desktop

import (
	"slices"
	"testing"

	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
)

func TestReactionCatalog(t *testing.T) {
	var p reactionPicker
	seen := map[string]bool{}
	for i, choice := range p.matches() {
		if seen[choice.key] || choice.key == "" {
			t.Fatal("invalid key", choice.key)
		}
		if i < len(quickReactions) && choice.key != quickReactions[i] {
			t.Fatal("shortcut order")
		}
		seen[choice.key] = true
	}
	if len(seen) <= len(quickReactions) {
		t.Fatal("only shortcuts visible")
	}
	if sheet := installedEmoji(); sheet != nil {
		for _, key := range sheet.keys {
			if !seen[key] {
				t.Fatal("missing", key)
			}
		}
	}
	t.Log("catalog size", len(seen))
	for q, want := range map[string]string{"狗头": "GLANCE", "加一": "JIAYI", " 在做了 ": "OnIt", "OneSECOND": "OneSecond", "☕": "Coffee"} {
		p.query = q
		if !slices.ContainsFunc(p.matches(), func(v reactionChoice) bool { return v.key == want }) {
			t.Fatal(q, want)
		}
	}
}

func TestMoreReactions(t *testing.T) {
	var ops []int32
	a, tt := actionWindow(t, true, func(p *pb.Packet) proto.Message {
		var r pb.Reaction
		if proto.Unmarshal(p.Payload, &r) != nil || r.Emoji != "OnIt" || r.Id != "msga" {
			t.Error("incorrect reaction", r.Emoji, r.Id)
		}
		ops = append(ops, p.Command)
		return &pb.ReactionReceipt{Count: 1}
	})
	tt.SetSize(730, 520)
	tt.Frame()
	m := a.chat.messages[0]
	menuChoice(t, tt, m.Content, "表情回应", "更多表情…")
	tt.Frame()
	if _, ok := tt.Find("搜索回应表情"); !ok {
		t.Fatal("picker not shown")
	}
	snapshot(t, tt, "reactions-compact")
	tt.Type("在做了")
	tt.Frame()
	tt.Frame()
	if len(a.chat.responses.picker.matches()) != 1 {
		t.Fatalf("did not filter %q", a.chat.responses.picker.query)
	}
	label := "回应 " + a.chat.responses.picker.items[0].name
	snapshot(t, tt, "reaction-search")
	click(t, tt, label)
	waitJobs(t, a, tt, 0)
	if !a.reacted(m, "OnIt") {
		t.Fatal("reaction missing")
	}
	click(t, tt, "回应 "+m.ID)
	tt.Frame()
	tt.Type("onit")
	tt.Frame()
	tt.Frame()
	click(t, tt, label)
	waitJobs(t, a, tt, 0)
	if a.reacted(m, "OnIt") || !slices.Equal(ops, []int32{protocol.PutReaction, protocol.DeleteReaction}) {
		t.Fatal("toggle", ops)
	}
}

func TestReactionScroll(t *testing.T) {
	a, tt := connected(t, &emojiFeed{})
	tt.SetSize(960, 645)
	waitJobs(t, a, tt, 0)
	click(t, tt, "回应 dog")
	tt.Frame()
	r, ok := tt.Find("回应 👍")
	if !ok {
		t.Fatal("no shortcut")
	}
	for range 3 {
		tt.Scroll(r.X+10, r.Y+10, 0, 2500)
		tt.Frame()
	}
	tt.Frame()
	snapshot(t, tt, "reaction-scroll")
	if _, ok := tt.Find("回应 👍"); ok {
		t.Fatal("grid did not scroll")
	}
	tt.Type("unmatched-query")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("没有匹配的表情") {
		t.Fatal("missing empty state")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.chat.responses.picker.target.ID != "" {
		t.Fatal("not dismissed")
	}
}
