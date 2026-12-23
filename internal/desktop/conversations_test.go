package desktop

import (
	"slices"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

func TestPinShelfAndReplies(t *testing.T) {
	a, tt := screen(t)
	for _, id := range []string{"lin", "release", "yang", "team", "xu"} {
		a.people[id].togglePin()
	}
	a.people["release"].muted = true
	first := a.chat.messages[0]
	last := a.chat.messages[len(a.chat.messages)-1]
	var replies []im.Message
	for i, text := range []string{"第二版颜色很舒服。", "同意，标题再靠左一点吧。", "好的，我来更新文档。"} {
		m := first
		m.ID = "reply" + number(i)
		m.Scope = "topic"
		m.Root = first.ID
		if i == 2 {
			m.Root = last.ID
		}
		m.Parent, m.Anchor = m.Root, m.Root
		m.Created = last.Created + int64(i+1)
		m.Content = text
		m.SenderName = []string{"周闻", "许知夏", "陆扬"}[i]
		replies = append(replies, m)
	}
	if _, err := a.db.Save(replies); err != nil {
		t.Fatal(err)
	}
	if err := a.open("studio"); err != nil {
		t.Fatal(err)
	}
	if len(a.chat.rows) != 5 || len(a.chat.previews[first.ID]) != 2 || len(a.chat.previews[last.ID]) != 1 {
		t.Fatal(a.chat.previews)
	}
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "shortcuts")
	click(t, tt, "1 条回复")
	tt.Frame()
	snapshot(t, tt, "discussion")
	if !tt.HasText("话题") {
		t.Fatal("missing discussion panel")
	}
	if a.pane.topic.key.ID != last.ID {
		t.Fatal("wrong thread")
	}
	a.selectPanel("")
	a.prefs.Dark = true
	tt.SetSize(730, 520)
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "compact-pins")
	click(t, tt, "展开全部置顶")
	snapshot(t, tt, "all-pins")
	if a.sidebar.filter != pinnedFilter {
		t.Fatal("grid not open")
	}
	click(t, tt, "置顶 许知夏")
	if a.active != "xu" {
		t.Fatal(a.active)
	}
	order := a.pinIDs()
	a.sampleArrival("yang")
	if !slices.Equal(a.pinIDs(), order) {
		t.Fatal("inbox reordered pins")
	}
	menuChoice(t, tt, "置顶 许知夏", "置顶")
	if a.people["xu"].pinned {
		t.Fatal("still pinned")
	}
}

func TestTopicFoldTargets(t *testing.T) {
	ms := []im.Message{{ID: "root"}, {ID: "quote", Parent: "root", Scope: "chat"}, {ID: "orphan", Root: "other", Scope: "topic"}}
	for i := range 8 {
		ms = append(ms, im.Message{ID: "reply" + number(i), Root: "root", Scope: "topic"})
	}
	rows, previews := foldTopics(ms, map[string]int{"root": 8}, "reply1")
	if len(rows) != 4 || rows[3].ID != "reply1" || len(previews["root"]) != 5 || previews["root"][0].ID != "reply3" {
		t.Fatal(rows, previews)
	}
}

func TestPeerAvatarIdentity(t *testing.T) {
	a := &App{}
	a.members.people = map[string]protocol.Profile{"11": {Name: "林小满"}}
	th := thread{chat: protocol.Chat{ID: "99", Name: "99", Type: im.Direct}}
	th.rememberPeer(im.Message{Direction: "in", From: "11"})
	th.rememberPeer(im.Message{Direction: "out", From: "22"})
	if th.peerID != "11" || a.chatName(&th) != "林小满" {
		t.Fatal(th)
	}
	if initials("123456789", false) != "" || initials("林小满", false) != "小满" || initials("产品设计组", true) != "产品" || initials("Alex Green", false) != "AG" {
		t.Fatal("bad fallback avatar")
	}
}

func TestRestoreDirectPeer(t *testing.T) {
	a, _ := screen(t)
	m := im.Message{ChatType: im.Direct, ChatID: "test", ID: "incoming", From: "123", Created: 10, Direction: "in", Type: 4, Scope: "chat"}
	out := m
	out.ID, out.Direction, out.From, out.Created = "latest", "out", "me", 11
	system := m
	system.ID, system.Type, system.From, system.Created = "system", im.SystemMessage, "admin", 12
	if _, err := a.db.Save([]im.Message{m, out, system}); err != nil {
		t.Fatal(err)
	}
	if got := a.db.RecentPeer(m.ChatID); got != "123" || a.db.RecentPeer("studio") != "" {
		t.Fatal(got)
	}
}
