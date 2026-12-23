package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	"finch/internal/localapi"
	"finch/internal/im"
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
