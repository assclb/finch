package protocol

import (
	"cmp"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	// FeedCardTypeMsgThread is entities.FeedCard.Type.MSG_THREAD (participated group topic card).
	FeedCardTypeMsgThread = 11
	// ThreadFeedIDPrefix namespaces MSG_THREAD feed items so they never collide with real chat IDs.
	ThreadFeedIDPrefix = "thread:"
)

// ThreadFeed holds metadata for a participated group topic card shown in the feed list.
type ThreadFeed struct {
	ThreadID      string
	ParentChatID  string
	ParentName    string
	RootMessageID string
	Subtitle      string
	ReplyCount    int
	LastPos       int32
	ReadPos       int32
	UpdateTime    int64
}

type rawFeedThread struct {
	id               string
	channelID        string
	topic            string
	updateTime       int64
	rootMessageID    string
	lastMessageID    string
	lastPos          int32
	replyCount       int32
	lastVisiblePos   int32
	lastVisibleMsgID string
	readPos          int32
	readBadgeCount   int32
	lastBadgeCount   int32
	createTime       int64
	subtitle         string
}

// decodeFeedThreads extracts map<string, entities.Thread> from PullFeedCardsResponse unknown field 8.
func decodeFeedThreads(raw []byte) map[string]rawFeedThread {
	var out map[string]rawFeedThread
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 8 && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			if k, th, ok := decodeFeedThreadEntry(entry); ok {
				if out == nil {
					out = map[string]rawFeedThread{}
				}
				out[k] = th
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			break
		}
		raw = raw[m:]
	}
	return out
}

func decodeFeedThreadEntry(raw []byte) (string, rawFeedThread, bool) {
	var key string
	var val []byte
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return "", rawFeedThread{}, false
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return "", rawFeedThread{}, false
			}
			key = s
			raw = raw[m:]
		case num == 2 && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return "", rawFeedThread{}, false
			}
			val = b
			raw = raw[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return "", rawFeedThread{}, false
			}
			raw = raw[m:]
		}
	}
	if key == "" || len(val) == 0 {
		return "", rawFeedThread{}, false
	}
	th := decodeRawFeedThread(val)
	if th.id == "" {
		th.id = key
	}
	return key, th, true
}

func decodeRawFeedThread(raw []byte) rawFeedThread {
	var th rawFeedThread
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		switch typ {
		case protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return th
			}
			raw = raw[m:]
			switch num {
			case 1:
				th.id = s
			case 2:
				th.channelID = s
			case 4:
				th.topic = strings.TrimSpace(s)
			case 7:
				th.rootMessageID = s
			case 8:
				th.lastMessageID = s
			case 19:
				th.lastVisibleMsgID = s
			case 24:
				th.subtitle = strings.TrimSpace(s)
			}
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return th
			}
			raw = raw[m:]
			switch num {
			case 6:
				th.updateTime = int64(v)
			case 9:
				th.lastPos = int32(v)
			case 11:
				th.replyCount = int32(v)
			case 18:
				th.lastVisiblePos = int32(v)
			case 20:
				th.readPos = int32(v)
			case 21:
				th.readBadgeCount = int32(v)
			case 22:
				th.lastBadgeCount = int32(v)
			case 23:
				th.createTime = int64(v)
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return th
			}
			raw = raw[m:]
		}
	}
	return th
}

func feedCardUpdateTime(card *pb.Entry) int64 {
	if card == nil {
		return 0
	}
	raw := card.ProtoReflect().GetUnknown()
	var updateTime, rankTime int64
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if typ == protowire.VarintType && (num == 3 || num == 6) {
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				break
			}
			if num == 3 {
				updateTime = int64(v)
			} else {
				rankTime = int64(v)
			}
			raw = raw[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			break
		}
		raw = raw[m:]
	}
	return max(updateTime, rankTime)
}

func (c *Client) buildThreadFeedChat(card *pb.Entry, th rawFeedThread, page *pb.Feed) (Chat, bool) {
	if th.id == "" || th.channelID == "" {
		return Chat{}, false
	}
	rootID := cmp.Or(th.rootMessageID, th.id)
	parentName := ""
	if parent := page.Chats[th.channelID]; parent != nil {
		parentName = strings.TrimSpace(parent.Name)
	}
	title := cmp.Or(th.topic, th.subtitle)
	if title != "" {
		title = strings.Join(strings.Fields(im.MentionText(title)), " ")
	}
	displayName := cmp.Or(title, parentName, "群聊话题")
	unread := max(0, int(th.lastBadgeCount-th.readBadgeCount))
	if th.lastBadgeCount == 0 && th.lastPos > th.readPos {
		unread = int(th.lastPos - th.readPos)
	}
	lastPos := max(th.lastVisiblePos, th.lastPos)
	updateTime := max(th.updateTime, feedCardUpdateTime(card))
	if updateTime == 0 {
		updateTime = th.createTime
	}

	var lastMsg im.Message
	lastID := cmp.Or(th.lastVisibleMsgID, th.lastMessageID)
	if item := page.Messages[lastID]; item != nil {
		parentChat := Chat{ID: th.channelID, Name: cmp.Or(parentName, th.channelID), SelfID: c.user.ID, Type: im.Group, Thread: true}
		if m, err := message(item, parentChat); err == nil {
			lastMsg = m
			if m.Created > updateTime {
				updateTime = m.Created
			}
		}
	}
	if lastMsg.Created == 0 {
		lastMsg.Created = updateTime
	}

	return Chat{
		ID:       ThreadFeedIDPrefix + th.id,
		Name:     displayName,
		SelfID:   c.user.ID,
		Type:     im.TopicGroup,
		Members:  2,
		Unread:   unread,
		Position: lastPos,
		Thread:   true,
		ThreadFeed: &ThreadFeed{
			ThreadID:      th.id,
			ParentChatID:  th.channelID,
			ParentName:    parentName,
			RootMessageID: rootID,
			Subtitle:      title,
			ReplyCount:    int(th.replyCount),
			LastPos:       lastPos,
			ReadPos:       th.readPos,
			UpdateTime:    updateTime,
		},
		Last: lastMsg,
	}, true
}
