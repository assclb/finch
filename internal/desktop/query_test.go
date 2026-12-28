package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"finch/internal/localapi"
)

func readLocal(t *testing.T, a *App, q localapi.Request) localapi.Reply {
	t.Helper()
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	return a.QuerySnapshot(q.Command).Run(q)
}

func TestQueryDoesNotNavigate(t *testing.T) {
	a, tt := screen(t)
	defer a.CloseMedia()
	tt.Frame()
	active := a.active
	p := a.people[active]
	p.draft = "私有草稿仅供本机编辑"
	p.reply = a.chat.messages[0]
	prior := a.db.Revision()
	other := a.people["lin"]
	unread := other.unread
	for _, cmd := range []string{"status", "context", "chats"} {
		reply := readLocal(t, a, localapi.Request{Command: cmd})
		data, err := json.Marshal(reply)
		if err != nil || !reply.OK || reply.Mode != "preview" || strings.Contains(string(data), p.draft) {
			t.Fatal(cmd, reply)
		}
	}
	r := readLocal(t, a, localapi.Request{Command: "chats", Unread: true, Limit: 1})
	if !r.OK || r.Next == "" {
		t.Fatal(r)
	}
	q := localapi.Request{Command: "messages", Chat: "lin", Limit: 1}
	page := readLocal(t, a, q)
	if !page.OK || page.Next == "" {
		t.Fatal(page)
	}
	q.Cursor = page.Next
	next := readLocal(t, a, q)
	if !next.OK || next.Next == page.Next {
		t.Fatal(next)
	}
	r = readLocal(t, a, localapi.Request{Command: "search", Term: "封面"})
	if !r.OK || len(r.Data.([]map[string]any)) == 0 {
		t.Fatal(r)
	}
	if a.active != active || unread != other.unread || p.draft == "" || p.reply.ID == "" || a.db.Revision() != prior {
		t.Fatal("read changed user state")
	}
}

func TestQueryOpenThreadAndAttachmentProjection(t *testing.T) {
	a, _ := screen(t)
	defer a.CloseMedia()
	root := a.chat.messages[0]
	m := root
	m.ID, m.Scope, m.Root, m.Anchor = "reply", "topic", root.ID, "server-thread"
	m.Attachment = &im.Attachment{Key: "must-not-appear", Name: "test.jpg", Image: true}
	m.ClientID = "private-cid"
	if _, err := a.db.Save([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	a.openTopic(m)
	for _, id := range []string{"", root.ID, m.ID} {
		r := readLocal(t, a, localapi.Request{Command: "thread", ID: id})
		if !r.OK || r.Scope != "local_cache" {
			t.Fatal(id, r)
		}
		data := r.Data.(map[string]any)
		if data["root"].(map[string]any)["message_id"] != root.ID || len(data["messages"].([]map[string]any)) != 1 {
			t.Fatal(r)
		}
	}
	r := readLocal(t, a, localapi.Request{Command: "inspect", ID: m.ID})
	raw, _ := json.Marshal(r)
	if !r.OK || !strings.Contains(string(raw), "test.jpg") || strings.Contains(string(raw), "must-not-appear") || strings.Contains(string(raw), "private-cid") {
		t.Fatal(string(raw))
	}
	if r = readLocal(t, a, localapi.Request{Command: "thread", Chat: "lin"}); r.Code != "no_thread" {
		t.Fatal(r)
	}
}

func TestQueryColdLiveChat(t *testing.T) {
	f := &fakeService{allow: true}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	a.live.inbox["a"].outbox = []*textDelivery{{phase: uncertainText}}
	for _, tc := range []struct {
		query localapi.Request
		code  string
	}{
		{localapi.Request{Command: "messages", Chat: "b"}, "not_cached"},
		{localapi.Request{Command: "inspect", ID: "missing"}, "not_cached"},
		{localapi.Request{Command: "messages", Chat: "unknown"}, "unknown_chat"},
		{localapi.Request{Command: "thread"}, "no_thread"},
		{localapi.Request{Command: "messages"}, ""},
	} {
		r := readLocal(t, a, tc.query)
		if r.Mode != "live" || r.Code != tc.code {
			t.Fatal(tc, r)
		}
	}
	r := readLocal(t, a, localapi.Request{Command: "status"})
	if r.Data.(map[string]any)["text_outbox"].(map[string]int)["unconfirmed"] != 1 || a.active != "a" || a.live.pending != 0 || len(f.keys) != 0 {
		t.Fatal(r)
	}
}

func TestQuerySnapshotAndPeople(t *testing.T) {
	a, _ := screen(t)
	defer a.CloseMedia()
	root := a.chat.messages[0]
	m := root
	m.ID = "doc-msg"
	m.Created = root.Created + 5
	m.Content = "参考文档 https://fzzz.feishu.cn/wiki/Ba1swAto8i12mYkHSpzcejBPnKR"
	if _, err := a.db.Save([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	sn := readLocal(t, a, localapi.Request{Command: "snapshot", Limit: 10})
	if !sn.OK || sn.Scope != "local_cache" {
		t.Fatalf("unexpected snapshot reply: %+v", sn)
	}
	raw, _ := json.Marshal(sn)
	if !strings.Contains(string(raw), "Ba1swAto8i12mYkHSpzcejBPnKR") || !strings.Contains(string(raw), `"context"`) {
		t.Fatalf("expected doc_links and context in snapshot: %s", string(raw))
	}
	ppl := readLocal(t, a, localapi.Request{Command: "people", Limit: 20})
	if !ppl.OK {
		t.Fatalf("unexpected people reply: %+v", ppl)
	}
	praw, _ := json.Marshal(ppl)
	if !strings.Contains(string(praw), `"user_id"`) {
		t.Fatalf("expected people list, got %s", string(praw))
	}
}

func TestQueryPeopleExcludesGroupNames(t *testing.T) {
	f := &fakeService{allow: true}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	// Simulate a group chat carrying a non-empty peerID; people must never use
	// the group chat's name as a person's display name.
	a.live.inbox["g1"] = &thread{chat: protocol.Chat{ID: "g1", Name: "专项群", Type: im.Group}, peerID: "u99"}
	a.chats = append(a.chats, storage.ChatSummary{ID: "g1", Name: "专项群", Type: im.Group})
	a.people["g1"] = &contact{name: "专项群", members: 10}
	ppl := readLocal(t, a, localapi.Request{Command: "people", Limit: 50})
	raw, _ := json.Marshal(ppl)
	if !ppl.OK || strings.Contains(string(raw), "专项群") {
		t.Fatalf("group name leaked into people list: %s", string(raw))
	}
}
