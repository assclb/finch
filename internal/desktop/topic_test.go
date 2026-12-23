package desktop

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
)

func TestTopicConversation(t *testing.T) {
	a, tt := screen(t)
	first := a.chat.messages[0]
	a.people["studio"].draft = "群里的草稿"
	menuChoice(t, tt, first.Content, "在话题中回复")
	click(t, tt, "话题回复输入框")
	tt.Type("第二版的留白更好。")
	tt.Frame()
	click(t, tt, "发送话题回复")
	if len(a.pane.topic.page.Messages) != 1 || a.chat.replyCounts[first.ID] != 1 {
		t.Fatal(a.pane.topic, a.chat.replyCounts)
	}
	child := a.pane.topic.page.Messages[0]
	click(t, tt, "回复 "+child.ID)
	click(t, tt, "话题回复输入框")
	tt.Type("标题可以再小一点。")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	rows := a.pane.topic.page.Messages
	if len(rows) != 2 || rows[1].Root != first.ID || rows[1].Parent != child.ID || rows[1].Content != "标题可以再小一点。" || a.people["studio"].draft != "群里的草稿" {
		t.Fatal(rows)
	}
	if !tt.HasText("我  第二版的留白更好。") {
		t.Fatal("missing nested reply context")
	}
	snapshot(t, tt, "topic")
	click(t, tt, "定位原消息")
	tt.Frame()
	click(t, tt, "2 条回复")
	click(t, tt, "回复 "+child.ID)
	tt.SetSize(730, 520)
	a.prefs.Dark = true
	tt.Frame()
	snapshot(t, tt, "topic-small")
	click(t, tt, "改为回复原消息")
	click(t, tt, "定位原消息")
	tt.Frame()
	if a.pane.name != "" || a.chat.focused != first.ID {
		t.Fatal(a.pane.name, a.chat.focused)
	}
	click(t, tt, "林小满")
	a.openTopic(a.chat.messages[0])
	if a.pane.name != "" {
		t.Fatal("private chat has topic actions")
	}
}

func TestTopicPagingAndRecall(t *testing.T) {
	a, tt := screen(t)
	first := a.chat.messages[0]
	var rows []im.Message
	for i := range 106 {
		m := first
		m.ID = fmt.Sprint("child", i)
		m.Root = first.ID
		m.Anchor = "server-thread-123"
		m.Scope = "topic"
		m.Content = fmt.Sprint("第", i, "条回复")
		rows = append(rows, m)
	}
	if _, e := a.db.Save(rows); e != nil {
		t.Fatal(e)
	}
	a.openTopic(rows[1])
	tt.Frame()
	if a.pane.topic.page.Messages[0].ID != "child56" || len(a.pane.topic.page.Messages) != 50 {
		t.Fatal("page size")
	}
	click(t, tt, "更早回复")
	click(t, tt, "更早回复")
	if len(a.pane.topic.page.Messages) != 6 || a.pane.topic.page.Messages[0].ID != "child0" {
		t.Fatal("missing earliest page")
	}
	click(t, tt, "较新回复")
	if a.pane.topic.page.Messages[0].ID != "child6" {
		t.Fatal("missing middle page")
	}
	a.pane.topic.draft.Text = "稍后发"
	first.Type, first.Removed, first.Content = 6, true, "[消息已撤回]"
	if _, e := a.db.Sync([]im.Message{first}); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	a.sendTopic()
	if a.pane.topic.draft.Text != "稍后发" || !tt.HasText("原消息已撤回，无法继续回复") {
		t.Fatal("sent on removed root")
	}
}

func TestTopicPersistentDraft(t *testing.T) {
	dir := t.TempDir()
	db, e := storage.Open(filepath.Join(dir, "preview.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	a, e := OpenLocal(db, time.Now(), dir)
	if e != nil {
		t.Fatal(e)
	}
	m := a.chat.messages[0]
	a.openTopic(m)
	a.pane.topic.draft.Text = "下周回复"
	a.selectPanel("")
	a.openTopic(a.chat.messages[2])
	if a.pane.topic.draft.Text != "" {
		t.Fatal("draft leaked")
	}
	a.people[a.active].draft = "会话草稿"
	if err := a.SaveLocal(); err != nil {
		t.Fatal(err)
	}
	a.CloseMedia()
	b, err := OpenLocal(db, time.Now(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.CloseMedia()
	b.openTopic(m)
	if b.pane.topic.draft.Text != "下周回复" || b.people[m.ChatID].draft != "会话草稿" {
		t.Fatal("missing draft")
	}
}

type topicPeer struct {
	fakeService
	draftSender
}

func TestConnectedTopic(t *testing.T) {
	gate := make(chan struct{})
	var keys []string
	c := protocol.New(protocol.Account{ID: "me", CanSend: true}, func(ctx context.Context, data []byte) ([]byte, error) {
		var p pb.Packet
		var r pb.Send
		if proto.Unmarshal(data, &p) != nil || p.Command != protocol.PutMessage || proto.Unmarshal(p.Payload, &r) != nil || r.Root != "msga" || r.Parent != "child" || !r.InThread || r.Chat != "a" {
			t.Error("invalid request", &r)
			return nil, protocol.ErrPacket
		}
		keys = append(keys, r.Cid)
		if len(keys) == 1 {
			return nil, context.DeadlineExceeded
		}
		<-gate
		p.Payload, _ = proto.Marshal(&pb.Receipt{Message: &pb.Message{Id: "sent", Chat: r.Chat, Cid: r.Cid, Sender: "me"}})
		return proto.Marshal(&p)
	})
	a, tt := connected(t, &topicPeer{fakeService: fakeService{allow: true}, draftSender: c})
	waitJobs(t, a, tt, 0)
	child := im.Message{ID: "child", ChatID: "a", ChatType: 2, Root: "msga", Parent: "msga", Anchor: "thread", Direction: "in", From: "201", SenderName: "小周", Type: 4, Content: "第一条", Scope: "topic", Created: 29}
	if err := a.applyPush([]im.Message{child}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The body can also appear verbatim in the sidebar before profiles arrive.
	menuChoice(t, tt, child.SenderName, "在话题中回复")
	d := a.pane.topic.draft
	d.Text = "回复上一条"
	a.sendTopic()
	waitJobs(t, a, tt, 0)
	if d.problem == "" || d.Text == "" || len(a.pane.topic.page.Messages) != 1 {
		t.Fatal("unconfirmed send")
	}
	a.sendTopic()
	a.sendTopic()
	d.Text = "新草稿"
	a.choose("b")
	close(gate)
	waitJobs(t, a, tt, 0)
	m, e := a.db.Get("a", "sent")
	if e != nil || m.Root != "msga" || m.Parent != "child" || d.Text != "新草稿" || a.active != "b" || len(keys) != 2 || keys[0] != keys[1] {
		t.Fatal(m, e, keys)
	}
	a.choose("a")
	waitJobs(t, a, tt, 0)
	a.live.account.CanSend = false
	a.openTopic(child)
	a.sendTopic()
	if a.live.pending != 0 || a.topicBlocked() == "" {
		t.Fatal("read-only send")
	}
}

type topicMediaPeer struct {
	fakeService
	uploads int
	posts   []protocol.Draft
}

func (s *topicMediaPeer) Upload(_ context.Context, _ protocol.Chat, _ im.Attachment, _ io.Reader) (string, error) {
	s.uploads++
	return "img_topic_1", nil
}

func (s *topicMediaPeer) Post(_ context.Context, _ protocol.Chat, d protocol.Draft) (string, error) {
	s.posts = append(s.posts, d)
	return fmt.Sprintf("sent-%d", len(s.posts)), nil
}

func TestTopicSendImageAndText(t *testing.T) {
	peer := &topicMediaPeer{fakeService: fakeService{allow: true}}
	a, tt := connected(t, peer)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	root := a.chat.messages[0]
	a.openTopic(root)
	tt.Frame()

	img := sampleImage(t, 80)
	a.attachTopic(a.pane.topic.key, nil, img, false)
	mediaIdle(t, a, tt)

	d := a.pane.topic.draft
	if len(d.attachments) != 1 || !d.attachments[0].ref.Image {
		t.Fatalf("expected 1 image attachment in topic draft, got %+v", d.attachments)
	}
	d.Text = "看下这张截图"
	a.sendTopic()
	waitJobs(t, a, tt, 0)

	if peer.uploads != 1 || len(peer.posts) != 2 {
		t.Fatalf("expected 1 upload + 2 posts (image then text), got uploads=%d posts=%+v", peer.uploads, peer.posts)
	}
	if !peer.posts[0].InThread || peer.posts[0].Root != root.ID || peer.posts[0].Attachment == nil || peer.posts[0].Attachment.Key != "img_topic_1" {
		t.Fatalf("first post should be thread image: %+v", peer.posts[0])
	}
	if !peer.posts[1].InThread || peer.posts[1].Root != root.ID || peer.posts[1].Text != "看下这张截图" {
		t.Fatalf("second post should be thread text: %+v", peer.posts[1])
	}
	if len(d.attachments) != 0 || d.Text != "" {
		t.Fatalf("topic draft should be cleared after send: text=%q atts=%d", d.Text, len(d.attachments))
	}
}

func TestTopicMentionSend(t *testing.T) {
	peer := &topicMediaPeer{fakeService: fakeService{allow: true}}
	a, tt := connected(t, peer)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	// Seed a group member in chat "a" (make it a group chat with a known member).
	a.people["a"].members = 3
	a.live.inbox["a"].chat.Type = im.Group
	a.live.inbox["a"].chat.Members = 3
	a.members.people = map[string]protocol.Profile{"201": {Name: "周伟华"}}
	a.roster.chats = map[string]*chatRoster{"a": {loaded: true, members: []colleague{{id: "201", name: "周伟华"}}}}

	root := a.chat.messages[0]
	a.openTopic(root)
	tt.Frame()

	click(t, tt, "话题提及成员")
	tt.Frame()
	click(t, tt, "@周伟华（201）")
	tt.Frame()

	d := a.pane.topic.draft
	if d.mentionOpen || len(d.mentions) != 1 || d.mentions[0].UserID != "201" || d.Text != "@周伟华 " {
		t.Fatalf("unexpected topic mention state: open=%v mentions=%+v text=%q", d.mentionOpen, d.mentions, d.Text)
	}
	d.Text += "帮忙看下"
	a.sendTopic()
	waitJobs(t, a, tt, 0)

	if len(peer.posts) != 1 || !peer.posts[0].InThread || peer.posts[0].Root != root.ID ||
		len(peer.posts[0].Mentions) != 1 || peer.posts[0].Mentions[0].UserID != "201" {
		t.Fatalf("topic mention post mismatch: %+v", peer.posts)
	}
	if len(d.mentions) != 0 || d.Text != "" {
		t.Fatalf("topic draft not cleared: mentions=%+v text=%q", d.mentions, d.Text)
	}
}

type topicReaderPeer struct {
	fakeService
	mentionCalls int
}

func (s *topicReaderPeer) ReaderStates(_ context.Context, _ protocol.Chat, ids []string, _ bool) (map[string]protocol.ReaderState, error) {
	out := make(map[string]protocol.ReaderState, len(ids))
	for _, id := range ids {
		out[id] = protocol.ReaderState{Read: 1, Unread: 1, Readers: []string{"201"}, Unreaders: []string{"202"}}
	}
	return out, nil
}

func (s *topicReaderPeer) MentionReadStates(_ context.Context, _ protocol.Chat, targets []protocol.MentionTarget) (map[string]protocol.ReaderState, error) {
	s.mentionCalls++
	out := make(map[string]protocol.ReaderState, len(targets))
	for _, tgt := range targets {
		out[tgt.MessageID] = protocol.ReaderState{Read: 1, Unread: 1, Readers: []string{"201"}, Unreaders: []string{"202"}}
	}
	return out, nil
}

func TestTopicMentionReadUnreadBadge(t *testing.T) {
	peer := &topicReaderPeer{fakeService: fakeService{allow: true}}
	a, tt := connected(t, peer)
	tt.SetSize(1100, 720)
	waitJobs(t, a, tt, 0)

	a.people["a"].members = 3
	a.live.inbox["a"].chat.Type = im.Group
	a.live.inbox["a"].chat.Members = 3

	root := a.chat.messages[0]
	reply := im.Message{
		ChatID:     "a",
		ChatType:   im.Group,
		ID:         "topic-reply-at",
		Scope:      "topic",
		Anchor:     root.ID,
		Root:       root.ID,
		Parent:     root.ID,
		ThreadOnly: true,
		From:       a.live.account.ID,
		SenderName: "我",
		Direction:  "out",
		Type:       4,
		Created:    root.Created + 10,
		Content:    "@周伟华 @梁观铨 看下",
		Fragments: []im.Fragment{
			{Start: 0, End: len("@周伟华"), MentionID: "201"},
			{Start: len("@周伟华 "), End: len("@周伟华 @梁观铨"), MentionID: "202"},
		},
	}
	if _, err := a.db.Sync([]im.Message{reply}); err != nil {
		t.Fatal(err)
	}
	a.openTopic(root)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if peer.mentionCalls == 0 {
		t.Fatal("expected MentionReadStates to be fetched for topic reply")
	}
	known1, read1 := a.mentionReadState(reply, "201")
	known2, read2 := a.mentionReadState(reply, "202")
	if !known1 || !read1 || !known2 || read2 {
		t.Fatalf("unexpected topic mention read states: 201=(%v,%v) 202=(%v,%v)", known1, read1, known2, read2)
	}

	// Clicking the reader ring button inside a topic must switch cleanly to 阅读详情 without panicking.
	click(t, tt, "阅读详情 "+reply.ID)
	tt.Frame()
	if a.pane.name != "阅读详情" || a.pane.receipt.ID != reply.ID {
		t.Fatalf("expected 阅读详情 panel for %s, got pane=%q receipt=%q", reply.ID, a.pane.name, a.pane.receipt.ID)
	}
}
