package protocol

import (
	"context"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

const (
	TopNoticeMessage      = 1
	TopNoticeAnnouncement = 2
)

// TopNotice describes a group chat's active top-pinned message or announcement
// returned by PullChatTopNoticeByIds (cmd=1103702).
type TopNotice struct {
	ChatID        string
	Kind          int // 1 = message, 2 = announcement
	MessageID     string
	Content       string
	DocURL        string
	NoticeVersion int64
	Closed        bool
	OperatorID    string
}

func (n TopNotice) Active() bool {
	return !n.Closed && ((n.Kind == TopNoticeMessage && n.MessageID != "") || (n.Kind == TopNoticeAnnouncement && (n.Content != "" || n.DocURL != "" || n.NoticeVersion > 0)))
}

// ChatTopNotice fetches the current top notice for one group chat via
// chats.PullChatTopNoticeByIdsRequest (cmd=1103702).
func (c *Client) ChatTopNotice(ctx context.Context, chatID string) (TopNotice, error) {
	if c.user.ID == "" || strings.TrimSpace(chatID) == "" {
		return TopNotice{}, ErrAccount
	}
	cid, err := strconv.ParseInt(strings.TrimSpace(chatID), 10, 64)
	if err != nil || cid <= 0 {
		return TopNotice{}, ErrPacket
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(cid))

	raw, _, err := c.callRaw(ctx, PullChatTopNotice, req, true)
	if err != nil {
		return TopNotice{}, err
	}
	return parseTopNoticeResponse(raw, chatID), nil
}

func parseTopNoticeResponse(raw []byte, wantChatID string) TopNotice {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			if notice, ok := parseTopNoticeEntry(entry); ok && (wantChatID == "" || notice.ChatID == wantChatID) {
				return notice
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return TopNotice{ChatID: wantChatID}
}

func parseTopNoticeEntry(raw []byte) (TopNotice, bool) {
	var out TopNotice
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return TopNotice{}, false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return TopNotice{}, false
			}
			out.ChatID = strconv.FormatInt(int64(v), 10)
			b = b[m:]
		case num == 1 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return TopNotice{}, false
			}
			out.ChatID = string(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return TopNotice{}, false
			}
			if !parseTopNoticeBody(v, &out) {
				return TopNotice{}, false
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return TopNotice{}, false
			}
			b = b[m:]
		}
	}
	return out, out.ChatID != ""
}

func parseTopNoticeBody(raw []byte, out *TopNotice) bool {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return false
			}
			if !parseTopNoticeContent(v, out) {
				return false
			}
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return false
			}
			out.NoticeVersion = int64(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return false
			}
			out.Closed = v != 0
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return false
			}
			if v > 0 {
				out.OperatorID = strconv.FormatInt(int64(v), 10)
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return false
			}
			b = b[m:]
		}
	}
	return true
}

func parseTopNoticeContent(raw []byte, out *TopNotice) bool {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return false
			}
			out.Kind = int(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return false
			}
			if v > 0 {
				out.MessageID = strconv.FormatInt(int64(v), 10)
			}
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return false
			}
			// Nested announcement info: field 1 is content, field 4 is docUrl
			ab := v
			for len(ab) > 0 {
				an, at, k := protowire.ConsumeTag(ab)
				if k < 0 {
					return false
				}
				ab = ab[k:]
				if an == 1 && at == protowire.BytesType {
					cv, km := protowire.ConsumeBytes(ab)
					if km < 0 {
						return false
					}
					out.Content = strings.TrimSpace(string(cv))
					ab = ab[km:]
					continue
				}
				if an == 4 && at == protowire.BytesType {
					dv, km := protowire.ConsumeBytes(ab)
					if km < 0 {
						return false
					}
					out.DocURL = strings.TrimSpace(string(dv))
					ab = ab[km:]
					continue
				}
				km := protowire.ConsumeFieldValue(an, at, ab)
				if km < 0 {
					return false
				}
				ab = ab[km:]
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return false
			}
			b = b[m:]
		}
	}
	return true
}
