package protocol

import (
	"cmp"
	"fmt"
	"strings"

	"finch/internal/im"
	"google.golang.org/protobuf/encoding/protowire"
)

// decodeAudioExtra extracts duration (ms) and server voice-to-text recognition
// from entities.AudioContent { key=1, duration=2, size=3, audioRecognition=4 }.
func decodeAudioExtra(raw []byte) (duration int, transcript string) {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return duration, transcript
			}
			duration = int(v)
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return duration, transcript
			}
			transcript = decodeAudioRecognition(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return duration, transcript
			}
			b = b[m:]
		}
	}
	return duration, transcript
}

// AudioRecognition { recognitionResult = 1 }
func decodeAudioRecognition(raw []byte) string {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			return strings.TrimSpace(string(v))
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return ""
}

// decodeVideoDuration extracts duration (ms) from entities.MediaContent { duration = 7 }.
func decodeVideoDuration(raw []byte) int {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 7 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			return int(v)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return 0
}

// decodeShareUser parses entities.ShareUserCardContent { userId=1, name=3, enUsName=4 }.
func decodeShareUser(raw []byte) (string, *im.ShareCard) {
	var uid, name, enName string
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
				uid = strings.TrimSpace(string(v))
			case 3:
				name = strings.TrimSpace(string(v))
			case 4:
				enName = strings.TrimSpace(string(v))
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	display := cmp.Or(name, enName)
	if uid == "" && display == "" {
		return "[名片]", nil
	}
	sub := ""
	if enName != "" && !strings.EqualFold(enName, display) {
		sub = enName
	}
	card := &im.ShareCard{
		Kind:     "user",
		ID:       uid,
		Title:    cmp.Or(display, uid),
		Subtitle: sub,
	}
	return "[名片] " + card.Title, card
}

// decodeShareGroup parses entities.ShareGroupChatContent { chat=1, chatId=4 }.
func decodeShareGroup(raw []byte) (string, *im.ShareCard) {
	var chatID, name, desc string
	var members int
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
			case 1: // nested entities.Chat
				cb := v
				for len(cb) > 0 {
					cn, ct, k := protowire.ConsumeTag(cb)
					if k < 0 {
						break
					}
					cb = cb[k:]
					if ct == protowire.BytesType {
						cv, km := protowire.ConsumeBytes(cb)
						if km < 0 {
							break
						}
						cb = cb[km:]
						switch cn {
						case 1:
							if chatID == "" {
								chatID = strings.TrimSpace(string(cv))
							}
						case 4:
							name = strings.TrimSpace(string(cv))
						case 11:
							desc = strings.TrimSpace(string(cv))
						}
						continue
					}
					if ct == protowire.VarintType && cn == 12 {
						cv, km := protowire.ConsumeVarint(cb)
						if km < 0 {
							break
						}
						cb = cb[km:]
						members = int(cv)
						continue
					}
					km := protowire.ConsumeFieldValue(cn, ct, cb)
					if km < 0 {
						break
					}
					cb = cb[km:]
				}
			case 4:
				if s := strings.TrimSpace(string(v)); s != "" {
					chatID = s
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
	if chatID == "" && name == "" {
		return "[群名片]", nil
	}
	sub := desc
	if sub == "" && members > 0 {
		sub = fmt.Sprintf("%d 名成员", members)
	}
	title := cmp.Or(name, "群聊")
	card := &im.ShareCard{
		Kind:     "group",
		ID:       chatID,
		Title:    title,
		Subtitle: sub,
	}
	return "[群名片] " + title, card
}

// decodeLocation parses entities.LocationContent { locationDescription=1, longitude=2, latitude=3 }.
func decodeLocation(raw []byte) (string, *im.ShareCard) {
	var name, desc, lng, lat string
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
			case 1: // LocationDescription { name=1, description=2 }
				db := v
				for len(db) > 0 {
					dn, dt, k := protowire.ConsumeTag(db)
					if k < 0 {
						break
					}
					db = db[k:]
					if dt == protowire.BytesType {
						dv, km := protowire.ConsumeBytes(db)
						if km < 0 {
							break
						}
						db = db[km:]
						if dn == 1 {
							name = strings.TrimSpace(string(dv))
						} else if dn == 2 {
							desc = strings.TrimSpace(string(dv))
						}
						continue
					}
					km := protowire.ConsumeFieldValue(dn, dt, db)
					if km < 0 {
						break
					}
					db = db[km:]
				}
			case 2:
				lng = strings.TrimSpace(string(v))
			case 3:
				lat = strings.TrimSpace(string(v))
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	if name == "" && desc == "" && (lng == "" || lat == "") {
		return "[位置]", nil
	}
	title := cmp.Or(name, desc, "位置")
	sub := ""
	if name != "" && desc != "" && desc != name {
		sub = desc
	}
	if sub == "" && lng != "" && lat != "" {
		sub = lat + ", " + lng
	}
	card := &im.ShareCard{
		Kind:     "location",
		Title:    title,
		Subtitle: sub,
		Lat:      lat,
		Lng:      lng,
	}
	if sub != "" {
		return "[位置] " + title + " · " + sub, card
	}
	return "[位置] " + title, card
}

// decodeDocEntities extracts elementID -> docTitle from PostContent.docEntity (9)
// or TextContent.docEntity (4).
func decodeDocEntities(kind int, raw []byte) map[string]string {
	targetField := protowire.Number(0)
	switch kind {
	case 2:
		targetField = 9
	case 4:
		targetField = 4
	default:
		return nil
	}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == targetField && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			return parseDocEntityMap(v)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return nil
}

func parseDocEntityMap(raw []byte) map[string]string {
	var out map[string]string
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
			var elemID, title string
			eb := entry
			for len(eb) > 0 {
				en, et, k := protowire.ConsumeTag(eb)
				if k < 0 {
					break
				}
				eb = eb[k:]
				if et == protowire.BytesType {
					ev, km := protowire.ConsumeBytes(eb)
					if km < 0 {
						break
					}
					eb = eb[km:]
					if en == 1 {
						elemID = string(ev)
					} else if en == 2 {
						title = parseDocElementTitle(ev)
					}
					continue
				}
				km := protowire.ConsumeFieldValue(en, et, eb)
				if km < 0 {
					break
				}
				eb = eb[km:]
			}
			if elemID != "" && title != "" {
				if out == nil {
					out = make(map[string]string)
				}
				out[elemID] = title
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return out
}

func parseDocElementTitle(raw []byte) string {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			return strings.TrimSpace(string(v))
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return ""
}

// decodeMentionProp parses RichTextElement.MentionProperty { content = 2 } (tag=36).
func decodeMentionProp(prop []byte) string {
	b := prop
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			return strings.TrimSpace(string(v))
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return ""
}

func formatVoiceSummary(durationMs int, transcript string) string {
	secs := max(1, (durationMs+500)/1000)
	if durationMs <= 0 {
		if transcript != "" {
			return "[语音] " + transcript
		}
		return "[语音]"
	}
	label := fmt.Sprintf("[语音 %d\"]", secs)
	if transcript != "" {
		return label + " " + transcript
	}
	return label
}
