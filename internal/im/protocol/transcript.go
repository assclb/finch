package protocol

import (
	"cmp"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

type transcriptMeta struct {
	p2pCreator string
	p2pPartner string
	chatters   map[string]string
}

func parseTranscriptMeta(raw []byte) transcriptMeta {
	meta := transcriptMeta{}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			switch num {
			case 4: // p2p_creator_name
				meta.p2pCreator = strings.TrimSpace(string(v))
			case 5: // p2p_partner_name
				meta.p2pPartner = strings.TrimSpace(string(v))
			case 6: // map<string, ChatterInfo> chatters
				k, name := parseTranscriptChatterEntry(v)
				if k != "" && name != "" {
					if meta.chatters == nil {
						meta.chatters = make(map[string]string)
					}
					meta.chatters[k] = name
				}
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return meta
}

func parseTranscriptChatterEntry(raw []byte) (key, name string) {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			switch num {
			case 1:
				key = string(v)
			case 2:
				id, n := parseTranscriptChatterInfo(v)
				if key == "" {
					key = id
				}
				name = n
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return key, name
}

func parseTranscriptChatterInfo(raw []byte) (id, name string) {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			switch num {
			case 1:
				id = string(v)
			case 2:
				if s := strings.TrimSpace(string(v)); s != "" {
					name = s
				}
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return id, name
}

func decodeTranscript(raw []byte) im.Message {
	return decodeTranscriptDepth(raw, 0)
}

func decodeTranscriptDepth(raw []byte, depth int) im.Message {
	var record pb.Transcript
	if decode.Unmarshal(raw, &record) != nil {
		return im.Transcript("", nil, false)
	}
	meta := parseTranscriptMeta(raw)
	title := strings.TrimSpace(record.Name)
	if title == "" {
		if meta.p2pCreator != "" && meta.p2pPartner != "" {
			title = meta.p2pCreator + "和" + meta.p2pPartner
		} else {
			title = cmp.Or(meta.p2pCreator, meta.p2pPartner)
		}
	}
	rows := make([]im.Message, 0, min(len(record.Messages), 100))
	for _, entry := range record.Messages {
		if entry == nil {
			continue
		}
		if len(rows) == 100 {
			return im.Transcript(title, rows, true)
		}
		senderName := cmp.Or(meta.chatters[entry.Sender], entry.Sender)
		m := im.Message{
			From:       entry.Sender,
			SenderName: senderName,
			Created:    entry.Created,
			Type:       int(entry.Kind),
			Removed:    entry.Removed || entry.Erased || entry.Status == 2,
		}
		if !m.Removed {
			if m.Type == im.TranscriptMessage {
				if depth < 4 {
					nested := decodeTranscriptDepth(entry.Body, depth+1)
					m.Content, m.Record = nested.Content, nested.Record
				} else {
					m.Content = "[聊天记录]"
				}
			} else {
				m.Content, m.Fragments = displayBody(m.Type, entry.Body)
				if m.Type == im.CardMessage {
					extra := decodeCardExtras(entry.Body)
					if extra.card != nil && (len(extra.card.Blocks) > 0 || extra.card.Title != "") {
						if plain := extra.card.PlainText(); plain != "" {
							m.Content = plain
							if extra.card.Title != "" && strings.HasPrefix(plain, extra.card.Title) {
								m.Fragments = []im.Fragment{{Heading: true, Start: 0, End: len(extra.card.Title)}}
							} else {
								m.Fragments = nil
							}
						}
					} else if m.Content == "[卡片]" && (extra.title != "" || extra.body != "") {
						m.Content, m.Fragments = formatJSONCardDisplay(extra.title, extra.body)
					}
				}
				m.Attachment = attachment(m.Type, entry.Body)
				switch m.Type {
				case im.ShareGroupMessage:
					m.Content, m.Share = decodeShareGroup(entry.Body)
				case im.ShareUserMessage:
					m.Content, m.Share = decodeShareUser(entry.Body)
				case im.LocationMessage:
					m.Content, m.Share = decodeLocation(entry.Body)
				case im.AudioMessage:
					if m.Attachment != nil {
						m.Content = formatVoiceSummary(m.Attachment.Duration, m.Attachment.Transcript)
					}
				}
			}
		}
		rows = append(rows, m)
	}
	return im.Transcript(title, rows, false)
}
