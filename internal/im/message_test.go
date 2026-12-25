package im_test

import (
	"finch/internal/im"
	"slices"
	"testing"
)

func TestScope(t *testing.T) {
	for _, c := range []struct {
		name         string
		chat, kind   int
		root, thread string
		topic        bool
		want         string
	}{
		{"direct reply", 1, 4, "r", "t", false, ""},
		{"ordinary group", 2, 4, "0", "m", false, ""},
		{"root alone", 2, 4, "r", "", false, ""},
		{"quote", 2, 4, "r", "r", false, ""},
		{"quote with own thread id", 2, 4, "r", "m", false, ""},
		{"quote promoted to topic root", 2, 4, "r", "m", true, "m"},
		{"topic group reply", 2, 4, "r", "", true, "r"},
		{"thread reply", 2, 4, "r", "t", false, "t"},
		{"topic root", 3, 4, "", "", false, "m"},
		{"modern topic group", 2, 4, "", "", true, "m"},
		{"topic notice", 3, 6, "", "", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := im.Message{ID: "m", ChatType: c.chat, Type: c.kind, Root: c.root}
			scope, anchor := m.ResolveScope(c.thread, c.topic)
			want := "chat"
			if c.want != "" {
				want = "topic"
			}
			if scope != want || anchor != c.want {
				t.Fatalf("got %q %q", scope, anchor)
			}
		})
	}
}

func TestChat(t *testing.T) {
	for _, c := range []struct {
		chat         im.Chat
		self, thread bool
	}{
		{im.Chat{Type: 1, Members: 1}, true, false},
		{im.Chat{Type: 1, Users: 1}, true, false},
		{im.Chat{Type: 1, Users: 2}, false, false},
		{im.Chat{Type: 2, Users: 1, Mode: 2}, false, true},
		{im.Chat{Type: 2, Mode: 3}, false, true},
		{im.Chat{Type: 3}, false, true},
	} {
		if c.chat.IsSelf() != c.self || c.chat.IsThread() != c.thread {
			t.Fatal(c.chat)
		}
	}
}

func TestDecodedRecord(t *testing.T) {
	m, err := im.Decode([]byte(`{"chat_id":"c","msg_id":"90071992547409931234","chat_type":2,"msg_type":4,"content":"hello","parent_id":"p","root_id":"r","scope":"topic","anchor":"t","at_me":true,"position":null}`))
	if err != nil || m.ID != "90071992547409931234" || m.Anchor != "t" || m.Parent != "p" || !m.Mentioned || m.Direction != "in" || m.Content != "hello" {
		t.Fatal(m, err)
	}
}

func TestDisplay(t *testing.T) {
	for _, c := range []struct{ fields, want string }{
		{`"msg_type":4,"content_data":{"text":"你好"}`, "你好"},
		{`"msg_type":2,"content_data":{"title":"标题","text":"正文"}`, "[富文本] 标题\n正文"},
		{`"msg_type":3,"content_data":{"name":"note.pdf"}`, "[文件] note.pdf"},
		{`"msg_type":5,"content":"[图片] imageKey=example"`, "[图片]"},
		{`"msg_type":20,"content_data":{"locationDescription":{"name":"A","description":"B"}}`, "[位置] A B"},
		{`"msg_type":7`, "[语音]"},
		{`"msg_type":15,"content_data":{"name":"movie"}`, "[视频] movie"},
		{`"msg_type":9999`, "[未知消息]"},
	} {
		m, err := im.Decode([]byte(`{"chat_id":"c","msg_id":"m",` + c.fields + `}`))
		if err != nil || m.Content != c.want {
			t.Fatal(m, err)
		}
	}
}

func TestInvalid(t *testing.T) {
	for _, line := range []string{`null`, `{`, `{"chat_id":"c"}`, `{"msg_id":"m"}`, `{"chat_id":"c","msg_id":"m","position":-1}`, `{"chat_id":"c","msg_id":"m","scope":"topic"}`, `{"chat_id":"c","msg_id":"m","direction":"bad"}`} {
		if _, err := im.Decode([]byte(line)); err == nil {
			t.Fatal(line)
		}
	}
}

func TestMentions(t *testing.T) {
	users := []im.Mention{{Name: "林", UserID: "1"}, {Name: "林一", UserID: "2"}}
	got, err := im.SplitMentions("给@林一@林 看@未知", users)
	want := []im.Span{{Text: "给"}, {Text: "@林一", UserID: "2"}, {Text: "@林", UserID: "1"}, {Text: " 看@未知"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	if _, err = im.SplitMentions("@林", append(users, im.Mention{Name: "林", UserID: "3"})); err == nil {
		t.Fatal("ambiguous mention")
	}
}

func BenchmarkDecode(b *testing.B) {
	line := []byte(`{"chat_id":"c","msg_id":"90071992547409931234","chat_type":2,"msg_type":4,"content":"hello","position":14,"create_time":1710000000}`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := im.Decode(line); err != nil {
			b.Fatal(err)
		}
	}
}
