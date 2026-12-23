package protocol

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

type ChatMember struct {
	ID        string
	Name      string
	Nickname  string
	AvatarURL string
}

type ChatMembersPage struct {
	Members    []ChatMember
	NextCursor int64
	NextOffset string
}

// ChatMembers fetches one bounded page of members for a group chat via
// chats.PullChatChattersRequest (cmd=44). Callers should load on demand.
func (c *Client) ChatMembers(ctx context.Context, chatID string, cursor int64, offset string, limit int32) (ChatMembersPage, error) {
	if !validID(chatID) {
		return ChatMembersPage{}, ErrAccount
	}
	if limit <= 0 {
		limit = 100
	} else if limit > 200 {
		limit = 200
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendString(req, chatID)
	req = protowire.AppendTag(req, 2, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // needChatters = true
	if cursor > 0 {
		req = protowire.AppendTag(req, 3, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(cursor))
	}
	if offset != "" {
		req = protowire.AppendTag(req, 4, protowire.BytesType)
		req = protowire.AppendString(req, offset)
	}
	req = protowire.AppendTag(req, 5, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(limit))

	raw, isAck, err := c.callRaw(ctx, PullChatChatters, req, true)
	if err != nil {
		return ChatMembersPage{}, err
	}
	page, hasData, err := decodeChatMembers(raw)
	if err != nil {
		return ChatMembersPage{}, err
	}
	if isAck && !hasData {
		return ChatMembersPage{}, ErrPacket
	}
	return page, nil
}

func decodeChatMembers(raw []byte) (ChatMembersPage, bool, error) {
	members := map[string]ChatMember{}
	nicknames := map[string]string{}
	var page ChatMembersPage
	hasData := false

	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return ChatMembersPage{}, false, ErrPacket
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return ChatMembersPage{}, false, ErrPacket
			}
			raw = raw[m:]
			id, mem, ok := decodeChatterEntry(entry)
			if ok {
				members[id] = mem
				hasData = true
			}
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return ChatMembersPage{}, false, ErrPacket
			}
			raw = raw[m:]
			page.NextCursor = int64(v)
			hasData = true
		case num == 7 && typ == protowire.BytesType:
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return ChatMembersPage{}, false, ErrPacket
			}
			raw = raw[m:]
			if id, nick, ok := decodeNicknameEntry(entry); ok {
				nicknames[id] = nick
			}
		case num == 9 && typ == protowire.BytesType:
			v, m := protowire.ConsumeString(raw)
			if m < 0 {
				return ChatMembersPage{}, false, ErrPacket
			}
			raw = raw[m:]
			page.NextOffset = v
			hasData = true
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return ChatMembersPage{}, false, ErrPacket
			}
			raw = raw[m:]
		}
	}

	out := make([]ChatMember, 0, len(members))
	for id, mem := range members {
		if nick := strings.TrimSpace(nicknames[id]); nick != "" {
			mem.Nickname = nick
		}
		if mem.Name == "" {
			mem.Name = mem.Nickname
		}
		out = append(out, mem)
	}
	slices.SortFunc(out, func(a, b ChatMember) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	page.Members = out
	return page, hasData, nil
}

func decodeChatterEntry(raw []byte) (string, ChatMember, bool) {
	var key string
	var val []byte
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return "", ChatMember{}, false
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return "", ChatMember{}, false
			}
			raw = raw[m:]
			key = s
		case num == 2 && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return "", ChatMember{}, false
			}
			raw = raw[m:]
			val = b
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return "", ChatMember{}, false
			}
			raw = raw[m:]
		}
	}
	if !validID(key) || len(val) == 0 {
		return "", ChatMember{}, false
	}
	var pm pb.Member
	if decode.Unmarshal(val, &pm) != nil {
		return "", ChatMember{}, false
	}
	id := cmp.Or(pm.Id, key)
	if !validID(id) {
		return "", ChatMember{}, false
	}
	set := pm.Avatars
	url := cmp.Or(avatarURL(set.GetThumbnail(), set.GetThumbnailWebp(), pm.Image), avatarURL(set.GetMiddle(), set.GetOriginal()), pm.AvatarUrl)
	return id, ChatMember{ID: id, Name: strings.TrimSpace(pm.Name), AvatarURL: url}, true
}

func decodeNicknameEntry(raw []byte) (string, string, bool) {
	var id int64
	var nick string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return "", "", false
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return "", "", false
			}
			raw = raw[m:]
			id = int64(v)
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return "", "", false
			}
			raw = raw[m:]
			nick = s
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return "", "", false
			}
			raw = raw[m:]
		}
	}
	if id <= 0 || strings.TrimSpace(nick) == "" {
		return "", "", false
	}
	return strconv.FormatInt(id, 10), strings.TrimSpace(nick), true
}
