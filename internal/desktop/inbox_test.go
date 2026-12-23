package desktop

import (
	"context"
	"slices"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
)

type mentionFeed struct {
	fakeService
	draftSender
}

func (f *mentionFeed) History(_ context.Context, c protocol.Chat, _ string) (protocol.HistoryPage, error) {
	page := protocol.HistoryPage{}
	for i, id := range []string{"201", "202", "201", "me"} {
		m := im.Message{ChatID: c.ID, ChatType: c.Type, ID: number(i + 1), From: id, Direction: "in", Content: "请确认", Type: 4, Scope: "chat", Created: int64(i + 1)}
		if id == "me" {
			m.Direction = "out"
		}
		page.Messages = append(page.Messages, m)
	}
	return page, nil
}
func (f *mentionFeed) Profiles(_ context.Context, ids []string) (map[string]protocol.Profile, error) {
	return map[string]protocol.Profile{"201": {Name: "小安"}, "202": {Name: "小安"}}, nil
}

func TestGroupMemberPost(t *testing.T) {
	var keys []string
	peer := protocol.New(protocol.Account{ID: "me", CanSend: true}, func(ctx context.Context, data []byte) ([]byte, error) {
		var p pb.Packet
		var s pb.Send
		if proto.Unmarshal(data, &p) != nil || p.Command != protocol.PutMessage || proto.Unmarshal(p.Payload, &s) != nil || s.Chat != "a" || !slices.Equal(s.NotifyUsers, []int64{202}) || len(s.Content.GetRich().GetMentions()) != 1 || s.Content.GetRich().Plain != "@小安 看一下" {
			t.Error("bad mention", &s)
			return nil, protocol.ErrPacket
		}
		keys = append(keys, s.Cid)
		if len(keys) == 1 {
			return nil, context.DeadlineExceeded
		}
		p.Payload, _ = proto.Marshal(&pb.Receipt{Message: &pb.Message{Id: "received", Cid: s.Cid, Chat: s.Chat, Sender: "me"}})
		return proto.Marshal(&p)
	})
	a, tt := connected(t, &mentionFeed{fakeService{allow: true}, peer})
	waitJobs(t, a, tt, 0)
	click(t, tt, "会话信息")
	if len(a.groupMembers()) != 2 || !tt.HasText("201") || !tt.HasText("202") {
		t.Fatal(a.groupMembers())
	}
	snapshot(t, tt, "speakers")
	click(t, tt, "搜索群成员")
	tt.Type("202")
	tt.Frame()
	if tt.HasText("201") {
		t.Fatal("filter")
	}
	click(t, tt, "提及 小安（202）")
	p := a.people["a"]
	if p.draft != "@小安 " || len(p.mentions) != 1 {
		t.Fatal(p.draft)
	}
	click(t, tt, "输入消息")
	tt.Type("看一下")
	tt.Frame()
	click(t, tt, "发送")
	waitJobs(t, a, tt, 0)
	if len(keys) != 1 || p.draft != "" || len(p.mentions) != 0 || !tt.HasText("待确认") {
		t.Fatal(keys, p)
	}
	click(t, tt, "重发")
	click(t, tt, "确认重发")
	waitJobs(t, a, tt, 0)
	if len(keys) != 2 || keys[0] != keys[1] || p.draft != "" || len(p.mentions) > 0 {
		t.Fatal(keys, p)
	}
	click(t, tt, "输入消息")
	tt.Type("请 ＠小安")
	tt.Frame()
	tt.Frame()
	if tt.HasText("所有人") {
		t.Fatal("preview roster leaked")
	}
	snapshot(t, tt, "mention-connected")
	click(t, tt, "@小安（201）")
	if p.draft != "请 @小安 " || p.mentions[0].UserID != "201" {
		t.Fatal(p.draft, p.mentions)
	}
	p.mentions = append(p.mentions, im.Mention{Name: "小安", UserID: "202"})
	a.send(time.Now())
	waitJobs(t, a, tt, 0)
	if len(keys) != 2 || a.live.inbox["a"].warning == "" || p.draft == "" {
		t.Fatal("ambiguous mention sent")
	}
	a.live.account.CanSend = false
	if a.canMention() {
		t.Fatal("mentions on read-only client")
	}
}

func TestInboxMentionsAndMute(t *testing.T) {
	a, tt := screen(t)
	a.prefs.Alerts = true
	var alerts []string
	a.Notify = func(_, body string, _ func()) { alerts = append(alerts, body) }
	click(t, tt, "偏好设置")
	click(t, tt, "开启群聊仅提醒 @我")
	click(t, tt, "关闭面板")
	menuChoice(t, tt, "客户端研发", "模拟收到新消息")
	menuChoice(t, tt, "客户端研发", "模拟收到 @我")
	p := a.people["release"]
	id := p.latestMention()
	a.sampleArrival("release")
	a.sampleArrival("lin")
	tt.Frame()
	if !slices.Equal(alerts, []string{"有人在群里 @了你", "收到一条新消息"}) || id == "" || p.unread != 7 || !tt.HasText("@我") {
		t.Fatal(alerts, p)
	}
	snapshot(t, tt, "mentions-unread")
	menuChoice(t, tt, "客户端研发", "定位最近的 @我")
	tt.Frame()
	if a.active != "release" || a.chat.focused != id || p.unread != 0 || p.latestMention() != "" {
		t.Fatal(a.active, a.chat.focused, p)
	}
	a.HidePreview()
	a.simulateArrival("release", true)
	if p.unread != 1 || len(alerts) != 3 {
		t.Fatal("lost hidden-window alert")
	}
	a.ShowPreview()
	a.choose("lin")
	p.muted = true
	a.simulateArrival("release", true)
	if len(alerts) != 3 || p.unread != 2 {
		t.Fatal("mute")
	}
	a.markRead("release")
	if p.latestMention() != "" || p.unread != 0 {
		t.Fatal("read did not clear mention")
	}
}

func TestInboxReplayAndRecall(t *testing.T) {
	a, tt := connected(t, &fakeService{})
	waitJobs(t, a, tt, 0)
	alerts := 0
	a.prefs.Alerts = true
	a.Notify = func(_, body string, _ func()) { alerts++ }
	p := a.people["b"]
	m := im.Message{ID: "notice", ChatID: "b", Created: 52, Position: 2, Direction: "in", Type: 4, Content: "hello", Mentioned: true}
	push := func(rows ...im.Message) {
		if e := a.applyPush(rows); e != nil {
			t.Fatal(e)
		}
	}
	push(m)
	push(m)
	if p.latestMention() != m.ID || alerts != 1 || p.unread != 1 {
		t.Fatal("duplicate push")
	}
	m.Removed = true
	push(m)
	if p.latestMention() != "" || p.unread != 0 {
		t.Fatal("recalled mention")
	}
	m.Removed = false
	push(m)
	if alerts != 1 || p.unread != 0 {
		t.Fatal("replayed tombstone")
	}
}

func TestInboxColdNotice(t *testing.T) {
	a, tt := connected(t, &fakeService{})
	waitJobs(t, a, tt, 0)
	var open func()
	a.prefs.Alerts = true
	a.Notify = func(_, body string, f func()) { open = f }
	m := im.Message{ID: "msgb", ChatID: "b", Created: 20, Direction: "in", Type: 4, Content: "你好"}
	if e := a.applyPush([]im.Message{m}); e != nil {
		t.Fatal(e)
	}
	if open == nil {
		t.Fatal("missing notice")
	}
	open()
	waitJobs(t, a, tt, 0)
	if a.active != "b" || a.chat.focused != "msgb" || a.chat.firstUnread != "msgb" {
		t.Fatal(a.chat.focused, a.chat.firstUnread, a.problem)
	}
	tt.Key(0, ui.KeyEscape)
}
