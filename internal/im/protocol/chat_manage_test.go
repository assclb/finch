package protocol

import (
	"context"
	"slices"
	"testing"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestUserProfileOrgFields(t *testing.T) {
	var leader []byte
	leader = protowire.AppendTag(leader, 1, protowire.BytesType)
	leader = protowire.AppendString(leader, "999")
	leader = protowire.AppendTag(leader, 2, protowire.BytesType)
	leader = protowire.AppendString(leader, "王主管")

	var resp []byte
	resp = protowire.AppendTag(resp, 1, protowire.BytesType)
	resp = protowire.AppendString(resp, "客户端组")
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	resp = protowire.AppendString(resp, "寻星网络")
	resp = protowire.AppendTag(resp, 3, protowire.BytesType)
	resp = protowire.AppendString(resp, "专注做轻快的工具")
	resp = protowire.AppendTag(resp, 5, protowire.BytesType)
	resp = protowire.AppendString(resp, "dev@example.com")
	resp = protowire.AppendTag(resp, 6, protowire.BytesType)
	resp = protowire.AppendBytes(resp, leader)
	resp = protowire.AppendTag(resp, 9, protowire.BytesType)
	resp = protowire.AppendString(resp, "广州")
	resp = protowire.AppendTag(resp, 10, protowire.BytesType)
	resp = protowire.AppendString(resp, "E1024")

	client := New(Account{ID: "100"}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		if pkt.Command != PullUserProfile {
			t.Fatalf("cmd = %d, want %d", pkt.Command, PullUserProfile)
		}
		return proto.Marshal(&pb.Packet{Command: PullUserProfile, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
	})

	p, err := client.UserProfile(t.Context(), "201")
	if err != nil {
		t.Fatal(err)
	}
	if !p.OrgLoaded || p.Department != "客户端组" || p.Tenant != "寻星网络" || p.Email != "dev@example.com" || p.City != "广州" || p.EmployeeID != "E1024" || p.LeaderName != "王主管" {
		t.Fatalf("unexpected org profile: %+v", p)
	}
}

func TestChatPinMuteHideAndGroupManage(t *testing.T) {
	var seenCmds []int32
	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		seenCmds = append(seenCmds, pkt.Command)
		var payload []byte
		if pkt.Command == PutChat {
			conv, _ := proto.Marshal(&pb.Conversation{Id: "90099", Name: "新项目群", Type: 2})
			payload = protowire.AppendTag(payload, 1, protowire.BytesType)
			payload = protowire.AppendBytes(payload, conv)
		}
		return proto.Marshal(&pb.Packet{Command: pkt.Command, PayloadType: 1, Cid: pkt.Cid, Payload: payload})
	})

	if err := client.SetChatPin(t.Context(), "9001", true); err != nil {
		t.Fatal(err)
	}
	if err := client.SetChatPin(t.Context(), "9001", false); err != nil {
		t.Fatal(err)
	}
	if err := client.SetChatMute(t.Context(), "9001", true); err != nil {
		t.Fatal(err)
	}
	if err := client.HideChat(t.Context(), "9001"); err != nil {
		t.Fatal(err)
	}
	cid, err := client.CreateGroupChat(t.Context(), "新项目群", "简介", []string{"201", "202"})
	if err != nil || cid != "90099" {
		t.Fatalf("CreateGroupChat cid=%q err=%v", cid, err)
	}
	if err := client.AddChatMembers(t.Context(), "90099", []string{"203"}); err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveChatMembers(t.Context(), "90099", []string{"202"}); err != nil {
		t.Fatal(err)
	}
	newName, newDesc, newAnn, newIcon := "改名群", "新简介", "新公告", "img_key_1"
	if err := client.UpdateGroupChat(t.Context(), "90099", GroupChatPatch{
		Name: &newName, Description: &newDesc, Announcement: &newAnn, IconKey: &newIcon,
	}); err != nil {
		t.Fatal(err)
	}
	want := []int32{PutShortcuts, DeleteShortcuts, PatchChatSetting, ConfirmDeleteFeedCards, PutChat, PutChatChatter, DeleteChatChatter, PatchGroupChat}
	if !slices.Equal(seenCmds, want) {
		t.Fatalf("commands = %v, want %v", seenCmds, want)
	}
}

func TestSearchChatMessagesWithFilters(t *testing.T) {
	var msgMeta []byte
	msgMeta = protowire.AppendTag(msgMeta, 1, protowire.BytesType)
	msgMeta = protowire.AppendString(msgMeta, "777001")
	msgMeta = protowire.AppendTag(msgMeta, 2, protowire.VarintType)
	msgMeta = protowire.AppendVarint(msgMeta, 5) // IMAGE
	msgMeta = protowire.AppendTag(msgMeta, 4, protowire.VarintType)
	msgMeta = protowire.AppendVarint(msgMeta, 1797200000)
	msgMeta = protowire.AppendTag(msgMeta, 5, protowire.VarintType)
	msgMeta = protowire.AppendVarint(msgMeta, 42)
	msgMeta = protowire.AppendTag(msgMeta, 6, protowire.BytesType)
	msgMeta = protowire.AppendString(msgMeta, "9001")
	msgMeta = protowire.AppendTag(msgMeta, 8, protowire.BytesType)
	msgMeta = protowire.AppendString(msgMeta, "201")

	var resMeta []byte
	resMeta = protowire.AppendTag(resMeta, 5, protowire.BytesType)
	resMeta = protowire.AppendBytes(resMeta, msgMeta)

	var item []byte
	item = protowire.AppendTag(item, 1, protowire.BytesType)
	item = protowire.AppendString(item, "777001")
	item = protowire.AppendTag(item, 3, protowire.BytesType)
	item = protowire.AppendString(item, "<h>张三</h>")
	item = protowire.AppendTag(item, 4, protowire.BytesType)
	item = protowire.AppendString(item, "发布<h>截图</h>")
	item = protowire.AppendTag(item, 7, protowire.BytesType)
	item = protowire.AppendBytes(item, resMeta)

	var hdr []byte
	hdr = protowire.AppendTag(hdr, 4, protowire.VarintType)
	hdr = protowire.AppendVarint(hdr, 1) // hasMore
	hdr = protowire.AppendTag(hdr, 5, protowire.BytesType)
	hdr = protowire.AppendString(hdr, "tok-next")

	var resp []byte
	resp = protowire.AppendTag(resp, 1, protowire.BytesType)
	resp = protowire.AppendBytes(resp, hdr)
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	resp = protowire.AppendBytes(resp, item)

	client := New(Account{ID: "100"}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		if pkt.Command != UniversalSearch {
			t.Fatalf("cmd = %d, want %d", pkt.Command, UniversalSearch)
		}
		return proto.Marshal(&pb.Packet{Command: UniversalSearch, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
	})

	page, err := client.SearchChatMessages(t.Context(), ChatSearchFilter{
		ChatID:       "9001",
		Query:        "截图",
		SenderID:     "201",
		MessageTypes: []int32{5},
		StartTime:    1797000000,
		EndTime:      1797250000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextToken != "tok-next" || len(page.Hits) != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	h := page.Hits[0]
	if h.MessageID != "777001" || h.SenderName != "张三" || h.Summary != "发布截图" || h.Position != 42 || h.SenderID != "201" {
		t.Fatalf("unexpected hit: %+v", h)
	}
}

func TestConversationPeerID(t *testing.T) {
	makeConv := func(chatType int32, owner string, members int32, key string) *pb.Conversation {
		c := &pb.Conversation{Id: "7656000364679842782", Type: chatType, Owner: owner, Members: members}
		if key != "" {
			var unk []byte
			unk = protowire.AppendTag(unk, 10, protowire.BytesType)
			unk = protowire.AppendString(unk, key)
			c.ProtoReflect().SetUnknown(unk)
		}
		return c
	}
	if got := conversationPeerID(makeConv(1, "100", 2, "100:202"), "100"); got != "202" {
		t.Fatalf("self:peer -> got %q, want 202", got)
	}
	if got := conversationPeerID(makeConv(1, "202", 2, "202:100"), "100"); got != "202" {
		t.Fatalf("peer:self -> got %q, want 202", got)
	}
	if got := conversationPeerID(makeConv(1, "100", 1, "100:100"), "100"); got != "" {
		t.Fatalf("self:self -> got %q, want empty", got)
	}
	if got := conversationPeerID(makeConv(2, "202", 5, "100:202"), "100"); got != "" {
		t.Fatalf("group chat -> got %q, want empty", got)
	}
	if got := conversationPeerID(makeConv(1, "202", 2, ""), "100"); got != "202" {
		t.Fatalf("fallback owner -> got %q, want 202", got)
	}
}
