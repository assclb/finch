package desktop

import (
	"testing"
	"time"

	"finch/internal/localapi"
	"finch/internal/im"
	"finch/internal/im/protocol"
)

func TestGroupQuoteAndTopicStaySeparate(t *testing.T) {
	a, tt := screen(t)
	defer a.CloseMedia()
	now := time.Now()
	root := a.chat.messages[0]
	root.ID, root.ThreadID, root.Position = "original", "original", 3967
	root.Type, root.Content, root.Created = 2, "帮忙看一下数据", now.Unix()-1
	if _, err := a.db.Sync([]im.Message{root}); err != nil {
		t.Fatal(err)
	}
	post := func(key, text string, inThread bool) {
		t.Helper()
		d := protocol.Draft{Key: key, Parent: root.ID, Text: text, InThread: inThread}
		if err := a.echoDraft(d, nil, now); err != nil {
			t.Fatal(err)
		}
		if err := a.reloadTimeline(false); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	post("quote", "好的，稍等一下", false)
	q, err := a.db.Get(root.ChatID, "echo-quote")
	if err != nil || q.Parent != root.ID || q.Scope != "chat" || a.topicRoot(root) || tt.HasText("回复话题") || tt.HasText("1 条回复") || !tt.HasText(q.Content) {
		t.Fatal(q, err, a.chat.replyCounts)
	}
	snapshot(t, tt, "quote")
	click(t, tt, "定位原消息 "+q.ID)
	tt.Frame()
	if a.chat.focused != root.ID || a.pane.name == "话题" {
		t.Fatal("quote did not locate original")
	}
	r := readLocal(t, a, localapi.Request{Command: "inspect", ID: q.ID})
	row := r.Data.(map[string]any)
	if row["parent_id"] != root.ID || row["topic"] != nil || row["root_id"] != nil {
		t.Fatal(row)
	}
	for _, id := range []string{root.ID, q.ID} {
		if r = readLocal(t, a, localapi.Request{Command: "thread", ID: id}); r.Code != "not_thread" {
			t.Fatal(r)
		}
	}
	post("discussion", "这是话题里的补充", true)
	if a.chat.replyCounts[root.ID] != 1 || !a.topicRoot(root) || !tt.HasText(q.Content) {
		t.Fatal(a.chat.replyCounts)
	}
	r = readLocal(t, a, localapi.Request{Command: "thread", ID: root.ID})
	rows := r.Data.(map[string]any)["messages"].([]map[string]any)
	if len(rows) != 1 || rows[0]["message_id"] != "echo-discussion" || rows[0]["root_id"] != root.ID {
		t.Fatal(rows)
	}
	click(t, tt, "1 条回复")
	if len(a.pane.topic.page.Messages) != 1 || a.pane.topic.page.Messages[0].ID != "echo-discussion" {
		t.Fatal(a.pane.topic.page)
	}
	snapshot(t, tt, "mixed")
	a.openTopic(q)
	if a.pane.topic.key.ID != q.ID {
		t.Fatal("new thread on a quote followed the quoted message")
	}
}
