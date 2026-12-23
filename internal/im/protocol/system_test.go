package protocol

import (
	"testing"

	"finch/internal/im"
	"google.golang.org/protobuf/encoding/protowire"
)

func pbString(num protowire.Number, s string) []byte {
	var b []byte
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendString(b, s)
}

func pbVarint(num protowire.Number, v uint64) []byte {
	var b []byte
	b = protowire.AppendTag(b, num, protowire.VarintType)
	return protowire.AppendVarint(b, v)
}

func pbBytes(num protowire.Number, raw []byte) []byte {
	var b []byte
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, raw)
}

func pbMapBytes(num protowire.Number, k string, v []byte) []byte {
	var entry []byte
	entry = append(entry, pbString(1, k)...)
	entry = append(entry, pbBytes(2, v)...)
	return pbBytes(num, entry)
}

func pbContentItem(typ uint64, id, text string) []byte {
	var b []byte
	if typ != 0 {
		b = append(b, pbVarint(1, typ)...)
	}
	if id != "" {
		b = append(b, pbString(2, id)...)
	}
	if text != "" {
		b = append(b, pbString(3, text)...)
	}
	return b
}

func TestDecodeSystemMessageTopNotice(t *testing.T) {
	// Matches live Feishu CHAT_TOP_NOTICE_TOP_MESSAGE (type=601) payload.
	var cv []byte
	cv = append(cv, pbVarint(2, 5)...) // CHATTER
	cv = append(cv, pbString(3, "7029558787589685250")...)
	cv = append(cv, pbBytes(5, pbContentItem(5, "7029558787589685250", ""))...)

	var raw []byte
	raw = append(raw, pbString(1, "{name} clipped content to top.")...)
	raw = append(raw, pbVarint(3, 601)...)
	raw = append(raw, pbVarint(6, 601)...)
	raw = append(raw, pbMapBytes(8, "name", cv)...)

	text, frags := decodeSystemMessage(raw)
	if text != "7029558787589685250 置顶了一条消息" {
		t.Fatalf("unexpected text: %q", text)
	}
	if len(frags) != 1 || frags[0].MentionID != "7029558787589685250" || text[frags[0].Start:frags[0].End] != "7029558787589685250" {
		t.Fatalf("unexpected fragments: %+v", frags)
	}
}

func TestDecodeSystemMessageInviteMultipleUsers(t *testing.T) {
	var fromCV []byte
	fromCV = append(fromCV, pbBytes(5, pbContentItem(1, "1001", ""))...)

	var toCV []byte
	toCV = append(toCV, pbBytes(5, pbContentItem(1, "2001", ""))...)
	toCV = append(toCV, pbBytes(5, pbContentItem(1, "2002", ""))...)

	var raw []byte
	raw = append(raw, pbString(1, "{from_user} invited {to_users} to the group.")...)
	raw = append(raw, pbVarint(3, 7)...)
	raw = append(raw, pbMapBytes(8, "from_user", fromCV)...)
	raw = append(raw, pbMapBytes(8, "to_users", toCV)...)

	text, frags := decodeSystemMessage(raw)
	want := "1001 邀请 2001、2002 加入群聊"
	if text != want {
		t.Fatalf("got %q want %q", text, want)
	}
	if len(frags) != 3 {
		t.Fatalf("expected 3 mention fragments, got %+v", frags)
	}
	wantIDs := []string{"1001", "2001", "2002"}
	for i, id := range wantIDs {
		if frags[i].MentionID != id || text[frags[i].Start:frags[i].End] != id {
			t.Fatalf("frag %d mismatch: %+v in %q", i, frags[i], text)
		}
	}
}

func TestDecodeSystemMessageModifyGroupName(t *testing.T) {
	var fromCV, nameCV []byte
	fromCV = append(fromCV, pbBytes(5, pbContentItem(5, "1001", ""))...)
	nameCV = append(nameCV, pbBytes(5, pbContentItem(3, "", "微信小店"))...)

	var raw []byte
	raw = append(raw, pbString(1, "{from_user} changed the group name to {name}.")...)
	raw = append(raw, pbVarint(3, 1)...)
	raw = append(raw, pbMapBytes(8, "from_user", fromCV)...)
	raw = append(raw, pbMapBytes(8, "name", nameCV)...)

	text, frags := decodeSystemMessage(raw)
	want := "1001 将群名称修改为「微信小店」"
	if text != want {
		t.Fatalf("got %q want %q", text, want)
	}
	if len(frags) != 1 || frags[0].MentionID != "1001" {
		t.Fatalf("unexpected frags: %+v", frags)
	}
}

func TestDecodeSystemMessageFallbackTemplateAndInvalid(t *testing.T) {
	var userCV, actionCV []byte
	userCV = append(userCV, pbBytes(5, pbContentItem(1, "3003", ""))...)
	actionCV = append(actionCV, pbBytes(5, pbContentItem(7, "", "Withdraw"))...)

	var raw []byte
	raw = append(raw, pbString(1, "{user} pinned a tab. {undo}")...)
	raw = append(raw, pbVarint(3, 9999)...)
	raw = append(raw, pbMapBytes(8, "user", userCV)...)
	raw = append(raw, pbMapBytes(8, "undo", actionCV)...)

	text, frags := decodeSystemMessage(raw)
	if text != "3003 pinned a tab." {
		t.Fatalf("unexpected fallback text: %q", text)
	}
	if len(frags) != 1 || frags[0].MentionID != "3003" {
		t.Fatalf("unexpected fallback frags: %+v", frags)
	}

	emptyText, emptyFrags := decodeSystemMessage(nil)
	if emptyText != im.Placeholder(im.SystemMessage) || len(emptyFrags) != 0 {
		t.Fatalf("unexpected empty fallback: %q %+v", emptyText, emptyFrags)
	}
	badText, badFrags := decodeSystemMessage([]byte{0xff, 0xff, 0xff})
	if badText != "[系统消息]" || len(badFrags) != 0 {
		t.Fatalf("unexpected corrupt fallback: %q %+v", badText, badFrags)
	}
}

func TestDecodeSystemMessageInviteBotAndEnglishFallback(t *testing.T) {
	// Type 169: USER_INVITE_BOT_JOIN
	var fromCV, botCV []byte
	fromCV = append(fromCV, pbBytes(5, pbContentItem(1, "7535717114209370140", "纪婉婷"))...)
	botCV = append(botCV, pbBytes(5, pbContentItem(2, "7720469372862778666", "催一催！"))...)

	var raw []byte
	raw = append(raw, pbString(1, "{from_user} invited {bot} to the group. New members can view all chat history.")...)
	raw = append(raw, pbVarint(3, 169)...)
	raw = append(raw, pbMapBytes(8, "from_user", fromCV)...)
	raw = append(raw, pbMapBytes(8, "bot", botCV)...)

	text, frags := decodeSystemMessage(raw)
	want := "纪婉婷 邀请 催一催！ 加入群聊"
	if text != want || len(frags) != 2 {
		t.Fatalf("got %q (%d frags), want %q", text, len(frags), want)
	}

	// Unknown typeNum still localizes common English invite templates cleanly.
	var unk []byte
	unk = append(unk, pbString(1, "{from_user} invited {bot} to the group. New members can view all chat history.")...)
	unk = append(unk, pbVarint(3, 9876)...)
	unk = append(unk, pbMapBytes(8, "from_user", fromCV)...)
	unk = append(unk, pbMapBytes(8, "bot", botCV)...)

	fbText, fbFrags := decodeSystemMessage(unk)
	wantFB := "纪婉婷 邀请 催一催！ 加入群聊，新成员可查看历史消息"
	if fbText != wantFB || len(fbFrags) != 2 {
		t.Fatalf("fallback got %q (%d frags), want %q", fbText, len(fbFrags), wantFB)
	}
}
