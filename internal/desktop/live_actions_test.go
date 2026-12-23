package desktop

import (
	"context"
	"slices"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
)

// Use the real packet codec for writes, with a deterministic local inbox.
type actionFeed struct {
	fakeService
	messageActions
}

func actionWindow(t *testing.T, allow bool, handle func(*pb.Packet) proto.Message) (*App, *ui.Tester) {
	t.Helper()
	peer := protocol.New(protocol.Account{ID: "me", CanSend: allow}, func(ctx context.Context, wire []byte) ([]byte, error) {
		var p pb.Packet
		if proto.Unmarshal(wire, &p) != nil {
			return nil, protocol.ErrPacket
		}
		result := handle(&p)
		if result == nil {
			return nil, protocol.ErrPacket
		}
		var err error
		p.Payload, err = proto.Marshal(result)
		if err != nil {
			return nil, err
		}
		return proto.Marshal(&p)
	})
	a, tt := connected(t, &actionFeed{fakeService: fakeService{allow: allow}, messageActions: peer})
	waitJobs(t, a, tt, 0)
	return a, tt
}

func TestConnectedRead(t *testing.T) {
	gate := make(chan struct{})
	var calls []string
	a, tt := actionWindow(t, true, func(p *pb.Packet) proto.Message {
		var r pb.ReadRequest
		if p.Command != protocol.PutReadMessages || proto.Unmarshal(p.Payload, &r) != nil {
			t.Error("invalid read")
			return nil
		}
		calls = append(calls, r.Chat)
		if len(calls) == 1 {
			<-gate
			if r.Position != 4 || r.Chat != "b" {
				t.Error(&r)
			}
			return &pb.ReadReceipt{Position: 4}
		}
		if r.Chat == "b" {
			return &pb.ReadReceipt{Position: 3}
		}
		return &pb.ReadReceipt{Position: 6, Unread: 1}
	})
	b := a.live.inbox["b"]
	b.chat.Position = 4
	a.people["b"].unread = 3
	menuChoice(t, tt, "陈可", "标记已读")
	a.markRead("b")
	if a.people["b"].unread != 3 || !b.reading {
		t.Fatal("premature update")
	}
	if err := a.applyPush([]im.Message{{ID: "next", ChatID: "b", Created: 35, Position: 5, Direction: "in", Type: 4, Content: "新消息"}}); err != nil {
		t.Fatal(err)
	}
	close(gate)
	waitJobs(t, a, tt, 0)
	if len(calls) != 1 || a.people["b"].unread != 1 {
		t.Fatal(calls, a.people["b"].unread)
	}
	a.live.inbox["a"].chat.Position = 6
	a.people["a"].unread = 4
	click(t, tt, "会话列表操作")
	if err := tt.ChooseMenuItem("已加载会话全部标为已读"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if len(calls) != 3 || a.people["a"].unread != 1 || a.people["b"].unread != 1 || b.readError == "" {
		t.Fatal(calls, a.people, b.readError)
	}
	click(t, tt, "陈可")
	waitJobs(t, a, tt, 0)
	if len(calls) != 3 || a.people["b"].unread != 1 {
		t.Fatal("opening a chat acknowledged it")
	}
}

func TestConnectedReactionAndRecall(t *testing.T) {
	var calls []int32
	a, tt := actionWindow(t, true, func(p *pb.Packet) proto.Message {
		calls = append(calls, p.Command)
		if p.Command == protocol.RecallMessage {
			var r pb.RecallRequest
			if proto.Unmarshal(p.Payload, &r) != nil || r.Id != "own" {
				t.Error(&r)
			}
			if len(calls) == 4 {
				return nil
			}
			return &pb.RecallResponse{}
		}
		var r pb.Reaction
		if proto.Unmarshal(p.Payload, &r) != nil || r.Id != "msga" {
			t.Error(&r)
		}
		if r.Emoji == "OK" {
			return nil
		}
		return &pb.ReactionReceipt{Count: 5}
	})
	m := a.chat.messages[0]
	a.recall(m)
	menuChoice(t, tt, m.Content, "表情回应", "👍")
	waitJobs(t, a, tt, 0)
	if !a.reacted(m, "THUMBSUP") {
		t.Fatal("missing own reaction")
	}
	menuChoice(t, tt, m.Content, "表情回应", "👍")
	waitJobs(t, a, tt, 0)
	if a.reacted(m, "THUMBSUP") {
		t.Fatal("second click did not cancel reaction")
	}
	menuChoice(t, tt, m.Content, "表情回应", "👌")
	waitJobs(t, a, tt, 0)
	if !slices.Equal(calls, []int32{protocol.PutReaction, protocol.DeleteReaction, protocol.PutReaction}) || a.reacted(m, "OK") || !tt.HasText("回应更新失败，请重试") {
		t.Fatal(calls, a.reactions)
	}
	own := im.Message{ID: "own", ChatID: "a", Created: 28, From: "me", Direction: "out", Type: 4, Content: "收到了", Scope: "chat"}
	if err := a.applyPush([]im.Message{own}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.bookmark(own)
	a.people["a"].reply = own
	menuChoice(t, tt, own.Content, "撤回")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("撤回失败，请重试") {
		t.Fatal("missing error")
	}
	a.recall(own)
	a.recall(own)
	waitJobs(t, a, tt, 0)
	if len(calls) != 5 || !tt.HasText("等待撤回确认") || !tt.HasText(own.Content) {
		t.Fatal(calls)
	}
	snapshot(t, tt, "recall-pending")
	own.Removed = true
	own.Content = "[消息已撤回]"
	own.Type = 6
	if err := a.applyPush([]im.Message{own}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(own.Content) || tt.HasText("收到了") || len(a.stars) != 0 || a.people["a"].reply.ID != "" || a.live.updates[ref(own)] != nil {
		t.Fatal("recall not applied")
	}
}

func TestConnectedForward(t *testing.T) {
	var calls, keys []string
	a, tt := actionWindow(t, true, func(p *pb.Packet) proto.Message {
		var r pb.Transmit
		if p.Command != protocol.PutTransmit || proto.Unmarshal(p.Payload, &r) != nil || !slices.Equal(r.Chats, []string{"b"}) {
			t.Error("bad target")
			return nil
		}
		calls = append(calls, r.Id)
		keys = append(keys, r.Cids["b"])
		if len(calls) == 2 {
			return nil
		}
		return &pb.TransmitReceipt{Messages: map[string]*pb.Message{"b": {Id: "sent-" + r.Id, Cid: r.Cids["b"]}}}
	})
	a.prefs.Dark = true
	click(t, tt, "加载更早消息")
	waitJobs(t, a, tt, 0)
	a.toggleSelection(a.chat.messages[1])
	a.toggleSelection(a.chat.messages[0])
	tt.Frame()
	click(t, tt, "转发")
	click(t, tt, "转发给 陈可")
	click(t, tt, "更换会话")
	click(t, tt, "转发给 陈可")
	if len(calls) > 0 || a.active != "a" {
		t.Fatal("forward before confirmation")
	}
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	if a.pane.forward == nil || len(a.selection.rows) != 1 || a.selection.rows[0].ID != "msga" || a.active != "a" {
		t.Fatal(calls, a.selection.rows)
	}
	snapshot(t, tt, "forward-retry")
	click(t, tt, "查看目标会话")
	waitJobs(t, a, tt, 0)
	if a.active != "b" || a.pane.forward != nil || len(calls) != 2 {
		t.Fatal("checking target resubmitted")
	}
	click(t, tt, "查看转发")
	waitJobs(t, a, tt, 0)
	click(t, tt, "重试未确认消息")
	waitJobs(t, a, tt, 0)
	if !slices.Equal(calls, []string{"msgaearlier", "msga", "msga"}) || keys[0] == keys[1] || keys[1] == "" || keys[1] != keys[2] || a.active != "b" || a.pane.forward != nil {
		t.Fatal(calls, keys, a.active)
	}
}

func TestConnectedMergeSwitchAndReadOnly(t *testing.T) {
	gate := make(chan struct{})
	a, tt := actionWindow(t, true, func(p *pb.Packet) proto.Message {
		var r pb.Merge
		if p.Command != protocol.PutMerge || proto.Unmarshal(p.Payload, &r) != nil || !slices.Equal(r.Ids, []string{"msgaearlier", "msga"}) || r.Cids["b"] == "" {
			t.Error("bad merge")
			return nil
		}
		<-gate
		return &pb.MergeReceipt{Messages: map[string]*pb.Message{"b": {Id: "merged"}}}
	})
	click(t, tt, "加载更早消息")
	waitJobs(t, a, tt, 0)
	for _, m := range a.chat.messages {
		a.toggleSelection(m)
	}
	a.selectPanel("转发")
	tt.Frame()
	click(t, tt, "合并转发")
	click(t, tt, "转发给 陈可")
	click(t, tt, "确认转发")
	a.submitForward()
	click(t, tt, "关闭面板")
	a.selectPanel("我的收藏")
	close(gate)
	waitJobs(t, a, tt, 0)
	if a.active != "a" || a.pane.name != "我的收藏" || a.live.forwarding || a.live.retryForward != nil {
		t.Fatal("late response switched chats")
	}
	b, bt := actionWindow(t, false, func(*pb.Packet) proto.Message { t.Error("read-only write"); return nil })
	b.people["a"].unread = 1
	b.markRead("a")
	b.react(b.chat.messages[0], "OK")
	b.toggleSelection(b.chat.messages[0])
	b.prepareForward("b")
	b.submitForward()
	b.recall(im.Message{ID: "own", ChatID: "a", Direction: "out", From: "me"})
	waitJobs(t, b, bt, 0)
	if b.pane.forward != nil || b.people["a"].unread != 1 {
		t.Fatal("read-only state changed")
	}
}

func TestRecallInvalidatesForwardAndLateReaction(t *testing.T) {
	gate := make(chan struct{})
	a, tt := actionWindow(t, true, func(p *pb.Packet) proto.Message {
		if p.Command != protocol.PutReaction {
			t.Error("unexpected action")
		}
		<-gate
		return &pb.ReactionReceipt{}
	})
	m := a.chat.messages[0]
	menuChoice(t, tt, m.Content, "转发…")
	click(t, tt, "转发给 陈可")
	click(t, tt, "取消")
	if a.pane.name != "" || len(a.selection.rows) != 0 {
		t.Fatal("selection leaked")
	}
	a.bookmark(m)
	a.people["a"].reply = m
	a.react(m, "HEART")
	a.toggleSelection(m)
	a.selectPanel("转发")
	a.prepareForward("b")
	if a.pane.forward != nil {
		t.Fatal("busy source accepted")
	}
	m.Type, m.Removed, m.Content = 6, true, "[消息已撤回]"
	if err := a.syncPage(a.live.inbox["a"], protocol.HistoryPage{Messages: []im.Message{m}}, ""); err != nil {
		t.Fatal(err)
	}
	close(gate)
	waitJobs(t, a, tt, 0)
	if len(a.chat.responses.rows[m.ID]) != 0 || len(a.stars) != 0 || len(a.selection.rows) != 0 || a.people["a"].reply.ID != "" || a.pane.name != "" {
		t.Fatal("recalled state restored")
	}
}

func TestForwardChangedAfterPreview(t *testing.T) {
	a, tt := actionWindow(t, true, func(*pb.Packet) proto.Message { t.Error("sent changed content"); return nil })
	m := a.chat.messages[0]
	menuChoice(t, tt, m.Content, "转发…")
	click(t, tt, "转发给 陈可")
	m.Content, m.Updated = "修改过的消息", 100
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	if a.pane.forward == nil || a.pane.forward.warning == "" {
		t.Fatal("missing changed source warning")
	}
	m.Removed, m.Type, m.Content = true, 6, "[消息已撤回]"
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	if a.pane.forward != nil || len(a.selection.rows) != 0 {
		t.Fatal("stale forward plan")
	}
}
