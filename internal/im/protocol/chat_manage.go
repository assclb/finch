package protocol

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

// GroupChatPatch specifies fields to update on a group chat via PatchGroupChat (cmd=72).
type GroupChatPatch struct {
	Name         *string
	Description  *string
	Announcement *string
	IconKey      *string
}

// conversationPeerID extracts the partner user ID of a direct (P2P) chat from
// entities.Chat unknown field 10 ("<uidA>:<uidB>") without needing an inbound
// message first. Self-chats ("<self>:<self>") return "".
func conversationPeerID(v *pb.Conversation, selfID string) string {
	if v == nil || v.Type != im.Direct || selfID == "" {
		return ""
	}
	raw := v.ProtoReflect().GetUnknown()
	foundKey := false
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 10 && typ == protowire.BytesType {
			key, k := protowire.ConsumeString(raw)
			if k < 0 {
				break
			}
			raw = raw[k:]
			if a, b, ok := strings.Cut(strings.TrimSpace(key), ":"); ok {
				foundKey = true
				if a != "" && a != "0" && a != selfID {
					return a
				}
				if b != "" && b != "0" && b != selfID {
					return b
				}
				return ""
			}
			continue
		}
		k := protowire.ConsumeFieldValue(num, typ, raw)
		if k < 0 {
			break
		}
		raw = raw[k:]
	}
	if !foundKey && v.Members >= 2 && v.Owner != "" && v.Owner != "0" && v.Owner != selfID {
		return v.Owner
	}
	return ""
}

// conversationMuted inspects entities.Chat unknown field 27 (isRemind) and 29 (userSetting.isRemind).
func conversationMuted(v *pb.Conversation) (muted bool, known bool) {
	if v == nil {
		return false, false
	}
	raw := v.ProtoReflect().GetUnknown()
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		switch {
		case num == 27 && typ == protowire.VarintType:
			val, k := protowire.ConsumeVarint(raw)
			if k < 0 {
				return muted, known
			}
			muted, known = val == 0, true
			raw = raw[k:]
		case num == 29 && typ == protowire.BytesType:
			sub, k := protowire.ConsumeBytes(raw)
			if k < 0 {
				return muted, known
			}
			raw = raw[k:]
			if !known {
				for len(sub) > 0 {
					sn, st, snLen := protowire.ConsumeTag(sub)
					if snLen < 0 {
						break
					}
					sub = sub[snLen:]
					if sn == 1 && st == protowire.VarintType {
						sv, sk := protowire.ConsumeVarint(sub)
						if sk >= 0 {
							muted, known = sv == 0, true
						}
						break
					}
					sk := protowire.ConsumeFieldValue(sn, st, sub)
					if sk < 0 {
						break
					}
					sub = sub[sk:]
				}
			}
		default:
			k := protowire.ConsumeFieldValue(num, typ, raw)
			if k < 0 {
				return muted, known
			}
			raw = raw[k:]
		}
	}
	return muted, known
}

// conversationCrossTenant inspects entities.Chat unknown field 41 (isCrossTenant).
func conversationCrossTenant(v *pb.Conversation) bool {
	if v == nil {
		return false
	}
	raw := v.ProtoReflect().GetUnknown()
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 41 && typ == protowire.VarintType {
			val, k := protowire.ConsumeVarint(raw)
			if k >= 0 {
				return val != 0
			}
			break
		}
		k := protowire.ConsumeFieldValue(num, typ, raw)
		if k < 0 {
			break
		}
		raw = raw[k:]
	}
	return false
}

// SetChatPin pins or unpins a chat in Feishu's cloud shortcuts (cmd=1100 / cmd=1101).
func (c *Client) SetChatPin(ctx context.Context, chatID string, pinned bool) error {
	if c.user.ID == "" || strings.TrimSpace(chatID) == "" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	var sc []byte
	sc = protowire.AppendTag(sc, 1, protowire.BytesType)
	sc = protowire.AppendString(sc, chatID)
	sc = protowire.AppendTag(sc, 2, protowire.VarintType)
	sc = protowire.AppendVarint(sc, 1) // CHAT

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, sc)

	cmd := int32(DeleteShortcuts)
	if pinned {
		cmd = PutShortcuts
	}
	_, _, err := c.callRaw(ctx, cmd, req, true)
	return err
}

// SetChatMute enables or disables cloud notifications for a chat (cmd=60).
func (c *Client) SetChatMute(ctx context.Context, chatID string, muted bool) error {
	if c.user.ID == "" || strings.TrimSpace(chatID) == "" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	var setting []byte
	setting = protowire.AppendTag(setting, 1, protowire.VarintType)
	if muted {
		setting = protowire.AppendVarint(setting, 0) // isRemind = false
	} else {
		setting = protowire.AppendVarint(setting, 1) // isRemind = true
	}

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendString(req, chatID)
	req = protowire.AppendTag(req, 2, protowire.BytesType)
	req = protowire.AppendBytes(req, setting)
	req = protowire.AppendTag(req, 3, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // IS_REMIND

	_, _, err := c.callRaw(ctx, PatchChatSetting, req, true)
	return err
}

// HideChat removes a conversation from Feishu's active feed list (cmd=1025).
func (c *Client) HideChat(ctx context.Context, chatID string) error {
	if c.user.ID == "" || strings.TrimSpace(chatID) == "" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	var card []byte
	card = protowire.AppendTag(card, 1, protowire.BytesType)
	card = protowire.AppendString(card, chatID)
	card = protowire.AppendTag(card, 2, protowire.VarintType)
	card = protowire.AppendVarint(card, 1) // CHAT

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, card)

	_, _, err := c.callRaw(ctx, ConfirmDeleteFeedCards, req, true)
	return err
}

// CreateGroupChat creates a new group chat with the specified members (cmd=13).
func (c *Client) CreateGroupChat(ctx context.Context, name, desc string, userIDs []string) (string, error) {
	if c.user.ID == "" {
		return "", ErrAccount
	}
	if !c.user.CanSend {
		return "", ErrReadOnly
	}
	seen := map[string]bool{}
	var members []string
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		members = append(members, id)
	}
	if len(members) == 0 {
		return "", errors.New("请至少选择一位群成员")
	}

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, 2) // GROUP
	for _, id := range members {
		req = protowire.AppendTag(req, 2, protowire.BytesType)
		req = protowire.AppendString(req, id)
		req = protowire.AppendTag(req, 6, protowire.BytesType)
		req = protowire.AppendString(req, id)
	}
	if name = strings.TrimSpace(name); name != "" {
		req = protowire.AppendTag(req, 3, protowire.BytesType)
		req = protowire.AppendString(req, name)
	}
	if desc = strings.TrimSpace(desc); desc != "" {
		req = protowire.AppendTag(req, 4, protowire.BytesType)
		req = protowire.AppendString(req, desc)
	}
	req = protowire.AppendTag(req, 16, protowire.BytesType)
	req = protowire.AppendString(req, rand.Text())

	raw, _, err := c.callRaw(ctx, PutChat, req, true)
	if err != nil {
		return "", err
	}
	var chatID string
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			cb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			var conv pb.Conversation
			if decode.Unmarshal(cb, &conv) == nil && conv.Id != "" {
				chatID = conv.Id
			}
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	if chatID == "" {
		return "", ErrPacket
	}
	return chatID, nil
}

// AddChatMembers invites users into an existing group chat (cmd=47).
func (c *Client) AddChatMembers(ctx context.Context, chatID string, userIDs []string) error {
	if c.user.ID == "" || strings.TrimSpace(chatID) == "" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendString(req, chatID)
	count := 0
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		req = protowire.AppendTag(req, 2, protowire.BytesType)
		req = protowire.AppendString(req, id)
		count++
	}
	if count == 0 {
		return errors.New("请选择要添加的成员")
	}
	_, _, err := c.callRaw(ctx, PutChatChatter, req, true)
	return err
}

// RemoveChatMembers kicks members or leaves a group chat when userIDs contains self (cmd=45).
func (c *Client) RemoveChatMembers(ctx context.Context, chatID string, userIDs []string) error {
	if c.user.ID == "" || strings.TrimSpace(chatID) == "" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendString(req, chatID)
	count := 0
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		req = protowire.AppendTag(req, 2, protowire.BytesType)
		req = protowire.AppendString(req, id)
		count++
	}
	if count == 0 {
		return errors.New("请指定要移除的成员")
	}
	_, _, err := c.callRaw(ctx, DeleteChatChatter, req, true)
	return err
}

// UpdateGroupChat updates group name, description, announcement, or avatar key (cmd=72).
func (c *Client) UpdateGroupChat(ctx context.Context, chatID string, patch GroupChatPatch) error {
	if c.user.ID == "" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	cid, err := strconv.ParseInt(strings.TrimSpace(chatID), 10, 64)
	if err != nil || cid <= 0 {
		return ErrPacket
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(cid))

	var fields []uint64
	if patch.Name != nil {
		req = protowire.AppendTag(req, 2, protowire.BytesType)
		req = protowire.AppendString(req, strings.TrimSpace(*patch.Name))
		fields = append(fields, 1) // NAME
	}
	if patch.Description != nil {
		req = protowire.AppendTag(req, 4, protowire.BytesType)
		req = protowire.AppendString(req, strings.TrimSpace(*patch.Description))
		fields = append(fields, 3) // DESCRIPTION
	}
	if patch.Announcement != nil {
		req = protowire.AppendTag(req, 5, protowire.BytesType)
		req = protowire.AppendString(req, *patch.Announcement)
		fields = append(fields, 4) // ANNOUNCEMENT
	}
	if patch.IconKey != nil && strings.TrimSpace(*patch.IconKey) != "" {
		req = protowire.AppendTag(req, 15, protowire.BytesType)
		req = protowire.AppendString(req, strings.TrimSpace(*patch.IconKey))
		fields = append(fields, 2) // ICON_KEY
	}
	if len(fields) == 0 {
		return nil
	}
	for _, f := range fields {
		req = protowire.AppendTag(req, 999, protowire.VarintType)
		req = protowire.AppendVarint(req, f)
	}
	_, _, err = c.callRaw(ctx, PatchGroupChat, req, true)
	return err
}
