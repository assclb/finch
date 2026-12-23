package protocol

import (
	"cmp"
	"strings"
	"unicode"

	"finch/internal/im"
	"google.golang.org/protobuf/encoding/protowire"
)

type sysPart struct {
	text      string
	mentionID string
	isUser    bool
	isAction  bool
}

type sysContent struct {
	tmpl   string
	code   int32
	values map[string][]sysPart
}

// decodeSystemMessage decodes Feishu entities.SystemContent protobuf payloads
// into readable Chinese system notices, attaching MentionID fragments for any
// referenced users/chatters so the desktop layer can resolve live display names.
func decodeSystemMessage(raw []byte) (string, []im.Fragment) {
	if len(raw) == 0 {
		return "[系统消息]", nil
	}
	sc, ok := parseSystemContent(raw)
	if !ok {
		return "[系统消息]", nil
	}
	if hasCJK(sc.tmpl) {
		if text, frags := expandSystemTemplate(sc.tmpl, sc.values); text != "" {
			return text, frags
		}
	}
	if text, frags, matched := formatSystemByType(sc.code, sc.values); matched && text != "" {
		return text, frags
	}
	if sc.tmpl != "" {
		if text, frags := expandSystemTemplate(localizeEnglishSystemTemplate(sc.tmpl), sc.values); text != "" {
			return text, frags
		}
	}
	return "[系统消息]", nil
}

func parseSystemContent(raw []byte) (sysContent, bool) {
	var (
		sc      sysContent
		sysType int32
		typeNum int32
		legacy  map[string]string
		v5      map[string][]sysPart
		v7      map[string][]sysPart
		v8      map[string][]sysPart
		seen    bool
	)
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return sysContent{}, false
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return sysContent{}, false
			}
			sc.tmpl = strings.TrimSpace(s)
			seen = true
			raw = raw[m:]
		case num == 2 && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return sysContent{}, false
			}
			if k, v, ok := parseStringMapEntry(b); ok && k != "" {
				if legacy == nil {
					legacy = make(map[string]string)
				}
				legacy[k] = v
				seen = true
			}
			raw = raw[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return sysContent{}, false
			}
			sysType = int32(v)
			seen = true
			raw = raw[m:]
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return sysContent{}, false
			}
			typeNum = int32(v)
			seen = true
			raw = raw[m:]
		case (num == 5 || num == 7 || num == 8) && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return sysContent{}, false
			}
			k, parts, ok := parseContentValueMapEntry(b)
			if ok && k != "" && len(parts) > 0 {
				var target *map[string][]sysPart
				switch num {
				case 5:
					target = &v5
				case 7:
					target = &v7
				case 8:
					target = &v8
				}
				if *target == nil {
					*target = make(map[string][]sysPart)
				}
				(*target)[k] = parts
				seen = true
			}
			raw = raw[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return sysContent{}, false
			}
			raw = raw[m:]
		}
	}
	if !seen {
		return sysContent{}, false
	}
	sc.code = cmp.Or(typeNum, sysType)
	sc.values = make(map[string][]sysPart)
	for k, v := range legacy {
		if v = strings.TrimSpace(v); v != "" {
			sc.values[k] = []sysPart{{text: v}}
		}
	}
	for _, layer := range []map[string][]sysPart{v5, v7, v8} {
		for k, parts := range layer {
			if len(parts) == 1 && parts[0].isUser && parts[0].text == parts[0].mentionID {
				if prev := strings.TrimSpace(legacy[k]); prev != "" && !allDigits(prev) {
					parts[0].text = prev
				}
			}
			sc.values[k] = parts
		}
	}
	return sc, true
}

func parseStringMapEntry(b []byte) (string, string, bool) {
	var k, v string
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", "", false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return "", "", false
			}
			k = s
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return "", "", false
			}
			v = s
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return "", "", false
			}
			b = b[m:]
		}
	}
	return k, v, k != ""
}

func parseContentValueMapEntry(b []byte) (string, []sysPart, bool) {
	var k string
	var valBytes []byte
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", nil, false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return "", nil, false
			}
			k = s
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return "", nil, false
			}
			valBytes = v
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return "", nil, false
			}
			b = b[m:]
		}
	}
	if k == "" || len(valBytes) == 0 {
		return "", nil, false
	}
	return k, parseContentValue(valBytes), true
}

func parseContentValue(b []byte) []sysPart {
	var (
		id      string
		valType int32
		ids     []string
		text    string
		link    string
		items   []sysPart
	)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return nil
			}
			id = s
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return nil
			}
			valType = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return nil
			}
			if s != "" {
				ids = append(ids, s)
			}
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return nil
			}
			text = s
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			rawItem, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return nil
			}
			if p, ok := parseContentValueItem(rawItem); ok {
				items = append(items, p)
			}
			b = b[m:]
		case num == 6 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return nil
			}
			link = s
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return nil
			}
			b = b[m:]
		}
	}
	if len(items) > 0 {
		return items
	}
	if isUserContentType(valType) {
		if len(ids) > 0 {
			out := make([]sysPart, 0, len(ids))
			for _, uid := range ids {
				out = append(out, sysPart{text: uid, mentionID: uid, isUser: true})
			}
			return out
		}
		if id != "" {
			return []sysPart{{text: cmp.Or(strings.TrimSpace(text), id), mentionID: id, isUser: true}}
		}
	}
	if label := cmp.Or(strings.TrimSpace(text), strings.TrimSpace(link), strings.TrimSpace(id)); label != "" {
		return []sysPart{{text: label, isAction: valType == 7}}
	}
	return nil
}

func parseContentValueItem(b []byte) (sysPart, bool) {
	var (
		itemType int32
		id       string
		text     string
		link     string
		i18n     map[string]string
	)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return sysPart{}, false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return sysPart{}, false
			}
			itemType = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return sysPart{}, false
			}
			id = s
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return sysPart{}, false
			}
			text = s
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return sysPart{}, false
			}
			link = s
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			entry, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return sysPart{}, false
			}
			if k, v, ok := parseStringMapEntry(entry); ok && v != "" {
				if i18n == nil {
					i18n = make(map[string]string)
				}
				i18n[k] = v
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return sysPart{}, false
			}
			b = b[m:]
		}
	}
	localized := pickI18nText(i18n)
	if isUserContentType(itemType) && id != "" {
		return sysPart{
			text:      cmp.Or(localized, strings.TrimSpace(text), id),
			mentionID: id,
			isUser:    true,
		}, true
	}
	label := cmp.Or(localized, strings.TrimSpace(text), strings.TrimSpace(link), strings.TrimSpace(id))
	if label == "" {
		return sysPart{}, false
	}
	return sysPart{text: label, isAction: itemType == 7}, true
}

func isUserContentType(t int32) bool { return t == 1 || t == 2 || t == 5 }

func pickI18nText(m map[string]string) string {
	for _, k := range []string{"zh_cn", "zh_CN", "zh-CN", "zh-Hans", "zh"} {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	for _, k := range []string{"en_us", "en_US", "en-US", "en"} {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	for _, v := range m {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

type sysBuilder struct {
	out   strings.Builder
	frags []im.Fragment
}

func (b *sysBuilder) text(s string) { b.out.WriteString(s) }

func (b *sysBuilder) parts(list []sysPart) {
	wrote := 0
	for _, p := range list {
		if p.text == "" || p.isAction {
			continue
		}
		if wrote > 0 {
			b.out.WriteString("、")
		}
		start := b.out.Len()
		b.out.WriteString(p.text)
		if p.mentionID != "" {
			b.frags = append(b.frags, im.Fragment{Start: start, End: b.out.Len(), MentionID: p.mentionID})
		}
		wrote++
	}
}

func (b *sysBuilder) build() (string, []im.Fragment) {
	return strings.TrimSpace(b.out.String()), b.frags
}

func pickParts(vals map[string][]sysPart, keys ...string) []sysPart {
	for _, k := range keys {
		if p := vals[k]; len(p) > 0 {
			return p
		}
	}
	return nil
}

func pickUserParts(vals map[string][]sysPart, keys ...string) []sysPart {
	for _, k := range keys {
		if p := vals[k]; len(p) > 0 && hasUserPart(p) {
			return p
		}
	}
	if p := pickParts(vals, keys...); len(p) > 0 {
		return p
	}
	// If there is exactly one user-typed key in vals, use it.
	var single []sysPart
	count := 0
	for _, p := range vals {
		if hasUserPart(p) {
			single = p
			count++
		}
	}
	if count == 1 {
		return single
	}
	return nil
}

func pickNonUserParts(vals map[string][]sysPart, keys ...string) []sysPart {
	for _, k := range keys {
		if p := vals[k]; len(p) > 0 && !hasUserPart(p) && !allActions(p) {
			return p
		}
	}
	return nil
}

func hasUserPart(parts []sysPart) bool {
	for _, p := range parts {
		if p.isUser {
			return true
		}
	}
	return false
}

func allActions(parts []sysPart) bool {
	for _, p := range parts {
		if !p.isAction {
			return false
		}
	}
	return len(parts) > 0
}

func formatSystemByType(code int32, vals map[string][]sysPart) (string, []im.Fragment, bool) {
	actor := pickUserParts(vals, "from_user", "inviter", "name", "user", "operator", "owner", "changer", "sender")
	target := pickUserParts(vals, "to_users", "to_user", "bot", "bots", "invitees", "invitee", "members", "member", "new_members", "new_owner", "users", "user")
	var b sysBuilder

	emitActor := func(suffix string) (string, []im.Fragment, bool) {
		if len(actor) == 0 {
			return "", nil, false
		}
		b.parts(actor)
		b.text(" ")
		b.text(suffix)
		s, f := b.build()
		return s, f, true
	}

	switch code {
	case 601: // CHAT_TOP_NOTICE_TOP_MESSAGE
		return emitActor("置顶了一条消息")
	case 602: // CHAT_TOP_NOTICE_TOP_ANNOUNCEMENT
		return emitActor("置顶了群公告")
	case 603: // CHAT_TOP_NOTICE_TOP_THREAD
		return emitActor("置顶了一条话题")
	case 604: // CHAT_TOP_NOTICE_REMOVE
		return emitActor("移除了置顶内容")
	case 605: // ONLY_ADMINS_CAN_OPERATE_TOP_NOTICE
		return emitActor("设置仅群主和管理员可管理置顶内容")
	case 606: // ALL_MEMBERS_CAN_OPERATE_TOP_NOTICE
		return emitActor("设置所有群成员可管理置顶内容")
	case 607: // ONLY_ADMINS_CAN_OPERATE_TOP_NOTICE_THREAD
		return emitActor("设置仅群主和管理员可管理置顶话题")
	case 608: // ALL_MEMBERS_CAN_OPERATE_TOP_NOTICE_THREAD
		return emitActor("设置所有群成员可管理置顶话题")
	case 1, 145, 203: // USER_MODIFY_GROUP_NAME / TOPIC / CIRCLE
		if len(actor) == 0 {
			return "", nil, false
		}
		name := pickNonUserParts(vals, "name", "group_name", "chat_name", "title", "content")
		b.parts(actor)
		if len(name) > 0 {
			b.text(" 将群名称修改为「")
			b.parts(name)
			b.text("」")
		} else {
			b.text(" 修改了群名称")
		}
		s, f := b.build()
		return s, f, true
	case 2, 146, 201: // USER_MODIFY_GROUP_AVATAR
		return emitActor("修改了群头像")
	case 3, 202: // USER_MODIFY_GROUP_DESCRIPTION
		return emitActor("修改了群简介")
	case 4, 205: // USER_MODIFY_GROUP_SETTINGS
		return emitActor("修改了群设置")
	case 5, 24, 35, 74, 144, 185, 212, 306, 308, 400, 555: // USER_START_GROUP_AND_INVITE*
		if len(actor) == 0 {
			return "", nil, false
		}
		b.parts(actor)
		if len(target) > 0 && !samePartSlice(actor, target) {
			b.text(" 创建了群聊，并邀请 ")
			b.parts(target)
			b.text(" 加入")
		} else {
			b.text(" 创建了群聊")
		}
		s, f := b.build()
		return s, f, true
	case 6, 191, 305, 326, 618, 621: // SYSTEM_WELCOME_USER
		who := pickUserParts(vals, "to_users", "user", "name", "from_user")
		if len(who) == 0 {
			return "", nil, false
		}
		b.text("欢迎 ")
		b.parts(who)
		b.text(" 加入群聊")
		s, f := b.build()
		return s, f, true
	case 7, 23, 36, 73, 82, 88, 169, 195, 196, 197, 199, 200, 300, 307, 328, 329, 330, 331, 332, 616, 617, 624, 627, 630, 634: // USER_INVITE_OTHERS_JOIN / BOT_JOIN*
		if len(actor) == 0 || len(target) == 0 || samePartSlice(actor, target) {
			return "", nil, false
		}
		b.parts(actor)
		b.text(" 邀请 ")
		b.parts(target)
		b.text(" 加入群聊")
		s, f := b.build()
		return s, f, true
	case 8, 37, 208: // USER_QUIT_GROUP / MEETING / CIRCLE
		return emitActor("退出了群聊")
	case 9, 40, 210: // USER_REMOVE_OTHERS
		if len(actor) == 0 || len(target) == 0 || samePartSlice(actor, target) {
			return "", nil, false
		}
		b.parts(actor)
		b.text(" 将 ")
		b.parts(target)
		b.text(" 移出群聊")
		s, f := b.build()
		return s, f, true
	case 10, 209: // USER_REMOVE_GROUP_DESCRIPTION
		return emitActor("清除了群简介")
	case 12, 39, 41, 81, 147, 303: // DERIVE_FROM_P2P_CHAT / USER_START_GROUP
		return emitActor("创建了群聊")
	case 13, 622, 623: // USER_JOIN_VIA_SHARE*
		return emitActor("通过分享加入了群聊")
	case 14, 167, 192, 204: // TRANSFER_GROUP_CHAT_OWNER
		newOwner := pickUserParts(vals, "to_user", "new_owner", "owner", "to_users", "name", "from_user")
		if len(actor) > 0 && len(newOwner) > 0 && !samePartSlice(actor, newOwner) {
			b.parts(actor)
			b.text(" 将群主转让给了 ")
			b.parts(newOwner)
			s, f := b.build()
			return s, f, true
		}
		if len(newOwner) > 0 {
			b.parts(newOwner)
			b.text(" 已成为新群主")
			s, f := b.build()
			return s, f, true
		}
	case 15, 193: // TRANSFER_GROUP_CHAT_OWNER_AND_QUIT
		newOwner := pickUserParts(vals, "to_user", "new_owner", "to_users")
		if len(actor) > 0 && len(newOwner) > 0 && !samePartSlice(actor, newOwner) {
			b.parts(actor)
			b.text(" 退出了群聊，")
			b.parts(newOwner)
			b.text(" 成为新群主")
			s, f := b.build()
			return s, f, true
		}
		return emitActor("退出了群聊")
	case 16, 214: // WIPE_ANNOUNCEMENT
		return emitActor("清空了群公告")
	case 38: // USER_DISMISSED_MEETING_CHAT
		return emitActor("解散了会议群")
	case 42: // JOIN_DEPARTMENT_GROUP
		return emitActor("加入了部门群")
	case 43: // BUILD_FRIENDSHIP
		return "你们已成为好友，现在可以开始聊天了", nil, true
	case 47, 625, 626: // USER_JOIN_VIA_QR_CODE*
		return emitActor("通过扫描二维码加入了群聊")
	case 62, 84, 317, 318: // USER_OPEN_ONLY_ADMIN_POST*
		return emitActor("开启了仅群主和管理员可发言")
	case 63: // USER_SEPECIFY_MEMBERS_POST
		return emitActor("设置了指定成员可发言")
	case 66, 319, 320: // USER_OPEN_ANYONE_POST*
		return emitActor("开启了所有成员可发言")
	case 76: // WITHDRAW_ADDED_USER
		return emitActor("撤回了群成员邀请")
	case 154, 628, 629: // USER_JOIN_VIA_GROUP_LINK*
		return emitActor("通过群链接加入了群聊")
	case 313: // ADD_MEMBER_TO_ADMIN_LIST
		if len(actor) > 0 && len(target) > 0 && !samePartSlice(actor, target) {
			b.parts(actor)
			b.text(" 将 ")
			b.parts(target)
			b.text(" 设为群管理员")
			s, f := b.build()
			return s, f, true
		}
	case 314: // REMOVE_MEMBER_FROM_ADMIN_LIST
		if len(actor) > 0 && len(target) > 0 && !samePartSlice(actor, target) {
			b.parts(actor)
			b.text(" 取消了 ")
			b.parts(target)
			b.text(" 的群管理员身份")
			s, f := b.build()
			return s, f, true
		}
	case 323: // GROUP_NEW_MEMBERS_VIEW_CHAT_HISTORY_ON
		return emitActor("开启了新成员可查看历史消息")
	case 324: // GROUP_NEW_MEMBERS_VIEW_CHAT_HISTORY_OFF
		return emitActor("关闭了新成员查看历史消息")
	case 325: // GROUP_NEW_MEMBERS_CAN_VIEW_HISTORY_MESSAGES
		return "新成员可查看历史消息", nil, true
	case 304, 424, 425, 543, 554, 619, 620, 631, 632: // USER_JOIN_*
		return emitActor("加入了群聊")
	case 900: // INNER_VC_MEETING_CHAT_CONVERT_TO_NORMAL
		return "会议群已转为普通群聊", nil, true
	}
	return "", nil, false
}

func samePartSlice(a, b []sysPart) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].mentionID != b[i].mentionID || a[i].text != b[i].text {
			return false
		}
	}
	return true
}

func expandSystemTemplate(tmpl string, vals map[string][]sysPart) (string, []im.Fragment) {
	var b sysBuilder
	for i := 0; i < len(tmpl); {
		open := strings.IndexByte(tmpl[i:], '{')
		if open < 0 {
			b.text(tmpl[i:])
			break
		}
		b.text(tmpl[i : i+open])
		start := i + open + 1
		closeRel := strings.IndexByte(tmpl[start:], '}')
		if closeRel < 0 {
			b.text(tmpl[i+open:])
			break
		}
		key := strings.TrimSpace(tmpl[start : start+closeRel])
		if parts, ok := vals[key]; ok && len(parts) > 0 {
			if !allActions(parts) {
				b.parts(parts)
			}
		} else {
			// Leave literal placeholder if unknown key.
			b.text(tmpl[i+open : start+closeRel+1])
		}
		i = start + closeRel + 1
	}
	text, frags := b.build()
	if text == "" {
		return "", nil
	}
	return text, frags
}

func localizeEnglishSystemTemplate(tmpl string) string {
	s := strings.TrimSpace(tmpl)
	replacements := [][2]string{
		{" to the group. New members can view all chat history.", " 加入群聊，新成员可查看历史消息"},
		{" to this group. New members can view all chat history.", " 加入群聊，新成员可查看历史消息"},
		{" to the group. New members can view messages sent after they joined.", " 加入群聊，新成员可查看入群后的消息"},
		{" to this group. New members can view messages sent after they joined.", " 加入群聊，新成员可查看入群后的消息"},
		{" to the group. New members can only view new messages.", " 加入群聊，新成员仅可查看新消息"},
		{" to this group. New members can only view new messages.", " 加入群聊，新成员仅可查看新消息"},
		{" to the group.", " 加入群聊"},
		{" to this group.", " 加入群聊"},
		{" to this chat.", " 加入群聊"},
		{" from the group.", " 移出群聊"},
		{" from this group.", " 移出群聊"},
		{" from this chat.", " 移出群聊"},
		{" invited ", " 邀请 "},
		{" added ", " 添加 "},
		{" removed ", " 将 "},
		{" left the group.", " 退出了群聊"},
		{" left this group.", " 退出了群聊"},
		{" left this chat.", " 退出了群聊"},
		{" joined the group via group link.", " 通过群链接加入了群聊"},
		{" joined this group via group link.", " 通过群链接加入了群聊"},
		{" joined the group via QR code.", " 通过扫描二维码加入了群聊"},
		{" joined this group via QR code.", " 通过扫描二维码加入了群聊"},
		{" joined the group.", " 加入了群聊"},
		{" joined this group.", " 加入了群聊"},
		{" joined this chat.", " 加入了群聊"},
		{" created the group.", " 创建了群聊"},
		{" clipped content to top.", " 置顶了一条消息"},
		{" changed the group name to ", " 将群名称修改为 "},
		{" changed the group avatar.", " 修改了群头像"},
		{" changed the group description.", " 修改了群简介"},
		{" cleared the group announcement.", " 清空了群公告"},
		{" became the new group owner.", " 已成为新群主"},
		{" transferred group ownership to ", " 将群主转让给了 "},
		{"New members can view all chat history.", "新成员可查看历史消息"},
		{"New members can view messages sent after they joined.", "新成员可查看入群后的消息"},
		{"New members can only view new messages.", "新成员仅可查看新消息"},
	}
	for _, r := range replacements {
		if strings.Contains(s, r[0]) {
			s = strings.ReplaceAll(s, r[0], r[1])
		}
	}
	// Collapse redundant double spaces left around placeholders or skipped actions.
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return strings.TrimSpace(s)
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
