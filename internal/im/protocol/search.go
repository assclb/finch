package protocol

import (
	"context"
	"crypto/rand"
	"strings"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	SearchUser    = "user"
	SearchBot     = "bot"
	SearchGroup   = "group"
	SearchMessage = "message"
)

type SearchResult struct {
	ID        string
	Kind      string
	Title     string
	Summary   string
	Extras    string
	AvatarKey string
}

// Search queries Feishu's UniversalSearch (cmd=11021) for colleagues, bots,
// group chats, and remote messages. Results are strictly bounded by pageSize.
func (c *Client) Search(ctx context.Context, query string, pageSize int32) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if pageSize <= 0 {
		pageSize = 15
	} else if pageSize > 20 {
		pageSize = 20
	}

	// Build SearchContext: tagName(1)="SMART_SEARCH", entityItems(2), commonFilter(3), sourceKey(5)="messenger"
	var searchCtx []byte
	searchCtx = protowire.AppendTag(searchCtx, 1, protowire.BytesType)
	searchCtx = protowire.AppendString(searchCtx, "SMART_SEARCH")

	appendEntity := func(kind uint64, withGroupFilter bool) {
		var item []byte
		item = protowire.AppendTag(item, 1, protowire.VarintType)
		item = protowire.AppendVarint(item, kind)
		if withGroupFilter {
			var gf []byte
			var filter []byte
			filter = protowire.AppendTag(filter, 2, protowire.BytesType)
			filter = protowire.AppendBytes(filter, gf)
			item = protowire.AppendTag(item, 2, protowire.BytesType)
			item = protowire.AppendBytes(item, filter)
		} else if kind == 2 || kind == 5 {
			item = protowire.AppendTag(item, 2, protowire.BytesType)
			item = protowire.AppendBytes(item, nil)
		}
		searchCtx = protowire.AppendTag(searchCtx, 2, protowire.BytesType)
		searchCtx = protowire.AppendBytes(searchCtx, item)
	}
	appendEntity(1, false) // USER
	appendEntity(2, false) // BOT
	appendEntity(3, true)  // GROUP_CHAT
	appendEntity(5, false) // MESSAGE

	var commonFilter []byte
	commonFilter = protowire.AppendTag(commonFilter, 1, protowire.VarintType)
	commonFilter = protowire.AppendVarint(commonFilter, 1) // includeOuterTenant
	searchCtx = protowire.AppendTag(searchCtx, 3, protowire.BytesType)
	searchCtx = protowire.AppendBytes(searchCtx, commonFilter)
	searchCtx = protowire.AppendTag(searchCtx, 5, protowire.BytesType)
	searchCtx = protowire.AppendString(searchCtx, "messenger")

	// Build SearchCommonRequestHeader
	var header []byte
	header = protowire.AppendTag(header, 1, protowire.BytesType)
	header = protowire.AppendString(header, rand.Text())
	header = protowire.AppendTag(header, 2, protowire.VarintType)
	header = protowire.AppendVarint(header, 1)
	header = protowire.AppendTag(header, 3, protowire.BytesType)
	header = protowire.AppendString(header, query)
	header = protowire.AppendTag(header, 5, protowire.BytesType)
	header = protowire.AppendBytes(header, searchCtx)
	header = protowire.AppendTag(header, 6, protowire.BytesType)
	header = protowire.AppendString(header, "zh_CN")
	header = protowire.AppendTag(header, 8, protowire.BytesType)
	header = protowire.AppendBytes(header, nil) // extraParam
	header = protowire.AppendTag(header, 11, protowire.VarintType)
	header = protowire.AppendVarint(header, uint64(pageSize))

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, header)

	raw, _, err := c.callRaw(ctx, UniversalSearch, req, true)
	if err != nil {
		return nil, err
	}
	return decodeSearchResponse(raw, int(pageSize))
}

func decodeSearchResponse(raw []byte, limit int) ([]SearchResult, error) {
	var results []SearchResult
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return nil, ErrPacket
		}
		raw = raw[n:]
		if num == 2 && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return nil, ErrPacket
			}
			raw = raw[m:]
			if item, ok := decodeSearchResult(entry); ok {
				results = append(results, item)
				if limit > 0 && len(results) >= limit {
					break
				}
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			return nil, ErrPacket
		}
		raw = raw[m:]
	}
	return results, nil
}

func decodeSearchResult(raw []byte) (SearchResult, bool) {
	var r SearchResult
	var entityType int32
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return SearchResult{}, false
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
			r.ID = s
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
			entityType = int32(v)
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
			r.Title = stripHighlight(s)
		case num == 4 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
			r.Summary = stripHighlight(s)
		case num == 5 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
			r.Extras = stripHighlight(s)
		case num == 6 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
			r.AvatarKey = s
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return SearchResult{}, false
			}
			raw = raw[m:]
		}
	}
	switch entityType {
	case 1:
		r.Kind = SearchUser
	case 2:
		r.Kind = SearchBot
	case 3:
		r.Kind = SearchGroup
	case 5:
		r.Kind = SearchMessage
	default:
		return SearchResult{}, false
	}
	if !validID(r.ID) || (r.Title == "" && r.Summary == "") {
		return SearchResult{}, false
	}
	return r, true
}

func stripHighlight(s string) string {
	s = strings.ReplaceAll(s, "<h>", "")
	s = strings.ReplaceAll(s, "</h>", "")
	return strings.TrimSpace(s)
}

// OpenDirectChat opens or creates a 1-on-1 chat with userID via PutChatRequest (cmd=13).
func (c *Client) OpenDirectChat(ctx context.Context, userID string) (string, error) {
	if c.user.ID == "" || !validID(userID) {
		return "", ErrAccount
	}
	if !c.user.CanSend {
		return "", ErrReadOnly
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // Direct
	req = protowire.AppendTag(req, 6, protowire.BytesType)
	req = protowire.AppendString(req, userID)

	raw, _, err := c.callRaw(ctx, PutChat, req, true)
	if err != nil {
		return "", err
	}
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return "", ErrPacket
		}
		raw = raw[n:]
		if num == 1 && typ == protowire.BytesType {
			cb, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return "", ErrPacket
			}
			raw = raw[m:]
			var conv pb.Conversation
			if decode.Unmarshal(cb, &conv) == nil && validID(conv.Id) {
				return conv.Id, nil
			}
			return "", ErrPacket
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			return "", ErrPacket
		}
		raw = raw[m:]
	}
	return "", ErrPacket
}

// ChatSearchFilter restricts UniversalSearch (cmd=11021) to cloud message
// history inside a single conversation, with optional sender/type/time filters.
type ChatSearchFilter struct {
	ChatID       string
	Query        string
	SenderID     string
	MessageTypes []int32
	StartTime    int64
	EndTime      int64
	PageToken    string
	PageSize     int32
}

type ChatSearchHit struct {
	MessageID  string
	ChatID     string
	SenderID   string
	SenderName string
	Summary    string
	Position   int32
	Created    int64
	MsgType    int32
}

type ChatSearchPage struct {
	Hits      []ChatSearchHit
	NextToken string
	HasMore   bool
}

// SearchChatMessages searches cloud message history inside f.ChatID via UniversalSearch (cmd=11021).
func (c *Client) SearchChatMessages(ctx context.Context, f ChatSearchFilter) (ChatSearchPage, error) {
	if c.user.ID == "" || strings.TrimSpace(f.ChatID) == "" {
		return ChatSearchPage{}, ErrAccount
	}
	query := strings.TrimSpace(f.Query)
	if query == "" && f.SenderID == "" && len(f.MessageTypes) == 0 && f.StartTime == 0 && f.EndTime == 0 {
		return ChatSearchPage{}, nil
	}
	pageSize := f.PageSize
	if pageSize <= 0 {
		pageSize = 15
	} else if pageSize > 20 {
		pageSize = 20
	}

	var msgFilter []byte
	if f.StartTime > 0 || f.EndTime > 0 {
		var tr []byte
		if f.StartTime > 0 {
			tr = protowire.AppendTag(tr, 1, protowire.VarintType)
			tr = protowire.AppendVarint(tr, uint64(f.StartTime))
		}
		if f.EndTime > 0 {
			tr = protowire.AppendTag(tr, 2, protowire.VarintType)
			tr = protowire.AppendVarint(tr, uint64(f.EndTime))
		}
		msgFilter = protowire.AppendTag(msgFilter, 1, protowire.BytesType)
		msgFilter = protowire.AppendBytes(msgFilter, tr)
	}
	if sid := strings.TrimSpace(f.SenderID); sid != "" {
		msgFilter = protowire.AppendTag(msgFilter, 2, protowire.BytesType)
		msgFilter = protowire.AppendString(msgFilter, sid)
	}
	msgFilter = protowire.AppendTag(msgFilter, 3, protowire.BytesType)
	msgFilter = protowire.AppendString(msgFilter, f.ChatID)
	for _, mt := range f.MessageTypes {
		if mt > 0 {
			msgFilter = protowire.AppendTag(msgFilter, 5, protowire.VarintType)
			msgFilter = protowire.AppendVarint(msgFilter, uint64(mt))
		}
	}

	var entFilter []byte
	entFilter = protowire.AppendTag(entFilter, 3, protowire.BytesType)
	entFilter = protowire.AppendBytes(entFilter, msgFilter)

	var entItem []byte
	entItem = protowire.AppendTag(entItem, 1, protowire.VarintType)
	entItem = protowire.AppendVarint(entItem, 5) // MESSAGE
	entItem = protowire.AppendTag(entItem, 2, protowire.BytesType)
	entItem = protowire.AppendBytes(entItem, entFilter)

	var searchCtx []byte
	searchCtx = protowire.AppendTag(searchCtx, 1, protowire.BytesType)
	searchCtx = protowire.AppendString(searchCtx, "MESSAGE_SEARCH")
	searchCtx = protowire.AppendTag(searchCtx, 2, protowire.BytesType)
	searchCtx = protowire.AppendBytes(searchCtx, entItem)
	searchCtx = protowire.AppendTag(searchCtx, 5, protowire.BytesType)
	searchCtx = protowire.AppendString(searchCtx, "messenger")

	var hdr []byte
	hdr = protowire.AppendTag(hdr, 1, protowire.BytesType)
	hdr = protowire.AppendString(hdr, rand.Text())
	hdr = protowire.AppendTag(hdr, 2, protowire.VarintType)
	hdr = protowire.AppendVarint(hdr, 1)
	hdr = protowire.AppendTag(hdr, 3, protowire.BytesType)
	hdr = protowire.AppendString(hdr, query)
	if f.PageToken != "" {
		hdr = protowire.AppendTag(hdr, 4, protowire.BytesType)
		hdr = protowire.AppendString(hdr, f.PageToken)
	}
	hdr = protowire.AppendTag(hdr, 5, protowire.BytesType)
	hdr = protowire.AppendBytes(hdr, searchCtx)
	hdr = protowire.AppendTag(hdr, 6, protowire.BytesType)
	hdr = protowire.AppendString(hdr, "zh_CN")
	hdr = protowire.AppendTag(hdr, 8, protowire.BytesType)
	hdr = protowire.AppendBytes(hdr, nil)
	hdr = protowire.AppendTag(hdr, 11, protowire.VarintType)
	hdr = protowire.AppendVarint(hdr, uint64(pageSize))

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, hdr)

	raw, _, err := c.callRaw(ctx, UniversalSearch, req, true)
	if err != nil {
		return ChatSearchPage{}, err
	}
	return decodeChatSearchPage(raw, f.ChatID, int(pageSize)), nil
}

func decodeChatSearchPage(raw []byte, defaultChat string, limit int) ChatSearchPage {
	var page ChatSearchPage
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			hb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return page
			}
			b = b[m:]
			for len(hb) > 0 {
				hn, ht, hnLen := protowire.ConsumeTag(hb)
				if hnLen < 0 {
					break
				}
				hb = hb[hnLen:]
				if hn == 4 && ht == protowire.VarintType {
					v, hm := protowire.ConsumeVarint(hb)
					if hm < 0 {
						break
					}
					page.HasMore = v != 0
					hb = hb[hm:]
				} else if hn == 5 && ht == protowire.BytesType {
					s, hm := protowire.ConsumeString(hb)
					if hm < 0 {
						break
					}
					page.NextToken = s
					hb = hb[hm:]
				} else {
					hm := protowire.ConsumeFieldValue(hn, ht, hb)
					if hm < 0 {
						break
					}
					hb = hb[hm:]
				}
			}
		case num == 2 && typ == protowire.BytesType:
			item, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return page
			}
			b = b[m:]
			if len(page.Hits) < limit {
				if hit, ok := decodeChatSearchHit(item, defaultChat); ok {
					page.Hits = append(page.Hits, hit)
				}
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return page
			}
			b = b[m:]
		}
	}
	return page
}

func decodeChatSearchHit(raw []byte, defaultChat string) (ChatSearchHit, bool) {
	var hit ChatSearchHit
	hit.ChatID = defaultChat
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return ChatSearchHit{}, false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ChatSearchHit{}, false
			}
			hit.MessageID = s
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ChatSearchHit{}, false
			}
			hit.SenderName = stripHighlight(s)
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ChatSearchHit{}, false
			}
			hit.Summary = stripHighlight(s)
			b = b[m:]
		case num == 7 && typ == protowire.BytesType:
			rm, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ChatSearchHit{}, false
			}
			b = b[m:]
			decodeResultMessageMeta(rm, &hit)
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return ChatSearchHit{}, false
			}
			b = b[m:]
		}
	}
	if !validID(hit.MessageID) {
		return ChatSearchHit{}, false
	}
	return hit, true
}

func decodeResultMessageMeta(raw []byte, hit *ChatSearchHit) {
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return
		}
		raw = raw[n:]
		if num == 5 && typ == protowire.BytesType {
			mm, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return
			}
			raw = raw[m:]
			for len(mm) > 0 {
				mn, mt, mnLen := protowire.ConsumeTag(mm)
				if mnLen < 0 {
					return
				}
				mm = mm[mnLen:]
				switch {
				case mn == 1 && mt == protowire.BytesType:
					s, k := protowire.ConsumeString(mm)
					if k < 0 {
						return
					}
					if s != "" {
						hit.MessageID = s
					}
					mm = mm[k:]
				case mn == 2 && mt == protowire.VarintType:
					v, k := protowire.ConsumeVarint(mm)
					if k < 0 {
						return
					}
					hit.MsgType = int32(v)
					mm = mm[k:]
				case mn == 4 && mt == protowire.VarintType:
					v, k := protowire.ConsumeVarint(mm)
					if k < 0 {
						return
					}
					hit.Created = int64(v)
					mm = mm[k:]
				case mn == 5 && mt == protowire.VarintType:
					v, k := protowire.ConsumeVarint(mm)
					if k < 0 {
						return
					}
					hit.Position = int32(v)
					mm = mm[k:]
				case mn == 6 && mt == protowire.BytesType:
					s, k := protowire.ConsumeString(mm)
					if k < 0 {
						return
					}
					if s != "" {
						hit.ChatID = s
					}
					mm = mm[k:]
				case mn == 8 && mt == protowire.BytesType:
					s, k := protowire.ConsumeString(mm)
					if k < 0 {
						return
					}
					hit.SenderID = s
					mm = mm[k:]
				default:
					k := protowire.ConsumeFieldValue(mn, mt, mm)
					if k < 0 {
						return
					}
					mm = mm[k:]
				}
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			return
		}
		raw = raw[m:]
	}
}
