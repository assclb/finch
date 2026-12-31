package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
)

func TestClassifyMentionDistinguishesAtMeAndAtAll(t *testing.T) {
	selfID := "u-me"
	cases := []struct {
		name      string
		msg       im.Message
		wantAtMe  bool
		wantAtAll bool
	}{
		{
			name: "explicit @me fragment",
			msg: im.Message{
				Content:   "@我 帮看下工单",
				Mentioned: true,
				Fragments: []im.Fragment{{Start: 0, End: 4, MentionID: selfID}},
			},
			wantAtMe:  true,
			wantAtAll: false,
		},
		{
			name: "@all broadcast only",
			msg: im.Message{
				Content:   "@所有人 明天团建",
				Mentioned: true,
				Fragments: []im.Fragment{{Start: 0, End: 10, MentionID: "all"}},
			},
			wantAtMe:  false,
			wantAtAll: true,
		},
		{
			name: "@all text without fragment",
			msg: im.Message{
				Content:   "@所有人 周五发版",
				Mentioned: true,
			},
			wantAtMe:  false,
			wantAtAll: true,
		},
		{
			name: "@all plus explicit @me",
			msg: im.Message{
				Content:   "@所有人 @我 请确认",
				Mentioned: true,
				Fragments: []im.Fragment{
					{Start: 0, End: 10, MentionID: "all"},
					{Start: 11, End: 15, MentionID: selfID},
				},
			},
			wantAtMe:  true,
			wantAtAll: true,
		},
		{
			name: "mentions someone else only",
			msg: im.Message{
				Content:   "@张三 看一下",
				Mentioned: false,
				Fragments: []im.Fragment{{Start: 0, End: 7, MentionID: "u-other"}},
			},
			wantAtMe:  false,
			wantAtAll: false,
		},
	}
	for _, tc := range cases {
		atMe, atAll := classifyMention(tc.msg, selfID)
		if atMe != tc.wantAtMe || atAll != tc.wantAtAll {
			t.Errorf("%s: got (atMe=%v, atAll=%v), want (%v, %v)", tc.name, atMe, atAll, tc.wantAtMe, tc.wantAtAll)
		}
	}
}

func TestBotReplyGateAndEmitIncoming(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "chat.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := &fakeService{allow: true, keys: []string{"seed"}}
	chat := protocol.Chat{ID: "chat-1", Name: "研发值守群", Type: im.Group, SelfID: "u-me"}
	app := NewConnected(ctx, db, svc)
	app.live.account = protocol.Account{ID: "u-me", Name: "我", CanSend: true}
	app.live.inbox["chat-1"] = &thread{chat: chat, loaded: true}
	app.people["chat-1"] = &contact{name: "研发值守群", members: 12, draft: "我手写到一半的草稿"}

	if app.BotReplyGate() {
		t.Fatal("bot reply gate must default to closed")
	}
	if err := app.SendBotReply("chat-1", "m-1", "", false, "测试回复"); !errors.Is(err, ErrBotGateClosed) {
		t.Fatalf("expected ErrBotGateClosed when gate is off, got %v", err)
	}
	if err := app.SendBotReaction("chat-1", "m-1", "OnIt", false); !errors.Is(err, ErrBotGateClosed) {
		t.Fatalf("expected ErrBotGateClosed for reaction when gate is off, got %v", err)
	}

	var gateEvents []bool
	app.OnBotGateChanged = func(open bool) { gateEvents = append(gateEvents, open) }
	app.SetBotReplyGate(true)
	if !app.BotReplyGate() || len(gateEvents) != 1 || !gateEvents[0] {
		t.Fatalf("expected gate open callback, got %v", gateEvents)
	}

	if err := app.SendBotReply("chat-1", "m-1", "", false, "引用回复正文"); err != nil {
		t.Fatalf("SendBotReply failed: %v", err)
	}
	// User's manual draft in the composer must remain intact.
	if app.people["chat-1"].draft != "我手写到一半的草稿" {
		t.Fatalf("bot reply overwrote user draft: %q", app.people["chat-1"].draft)
	}
	if len(app.live.inbox["chat-1"].outbox) != 1 {
		t.Fatalf("expected 1 queued delivery, got %d", len(app.live.inbox["chat-1"].outbox))
	}
	gotDraft := app.live.inbox["chat-1"].outbox[0].draft
	if gotDraft.Parent != "m-1" || gotDraft.Text != "引用回复正文" || gotDraft.InThread {
		t.Fatalf("unexpected draft: %+v", gotDraft)
	}

	// Emitted events deduplicate by message ID.
	var received []IncomingEvent
	app.OnIncomingMessage = func(ev IncomingEvent) { received = append(received, ev) }
	msg := im.Message{
		ID: "m-2", ChatID: "chat-1", ChatType: im.Group, Direction: "in",
		From: "u-colleague", SenderName: "林青", Content: "@我 查下 #49",
		Mentioned: true, Fragments: []im.Fragment{{Start: 0, End: 4, MentionID: "u-me"}},
	}
	app.emitIncoming(msg, false)
	app.emitIncoming(msg, false)
	if len(received) != 1 || !received[0].AtMe || received[0].AtAll || received[0].ChatName != "研发值守群" {
		t.Fatalf("unexpected emitted events: %+v", received)
	}

	// Self @mention emits once with FromSelf=true, while AI-signed replies and plain outbound messages are skipped.
	selfAt := im.Message{
		ID: "m-3", ChatID: "chat-1", ChatType: im.Group, Direction: "out",
		From: "u-me", SenderName: "我", Content: "@我 总结下刚才的工单",
	}
	aiReply := im.Message{
		ID: "m-4", ChatID: "chat-1", ChatType: im.Group, Direction: "out",
		From: "u-me", SenderName: "我", Content: "@我 好的\n\n— 本次消息来自 Gemini Neon",
	}
	plainOut := im.Message{
		ID: "m-5", ChatID: "chat-1", ChatType: im.Group, Direction: "out",
		From: "u-me", SenderName: "我", Content: "普通发言",
	}
	app.emitIncoming(selfAt, false)
	app.emitIncoming(aiReply, false)
	app.emitIncoming(plainOut, false)
	if len(received) != 2 || received[1].MsgID != "m-3" || !received[1].FromSelf || !received[1].AtMe {
		t.Fatalf("expected only self @mention emitted, got %+v", received)
	}
}
