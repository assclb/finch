package protocol

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	maxCardButtons        = 12
	cardActionMethodGet   = 1
	cardActionMethodPost  = 2
	cardActionMethodCmd   = 3
	cardActionMethodOpen  = 4
)

type cardActionDef struct {
	actionURL     string
	method        int32
	openURL       string
	cmd           int32
	payload       []byte
	params        map[string]string
	needUserID    bool
	needMessageID bool
}

type decodedCard struct {
	card    *im.CardDoc
	title   string
	body    string
	buttons []im.CardButton
}

func decodeCardExtras(raw []byte) decodedCard {
	var richBytes, headerBytes, resourceBytes []byte
	actions := map[string]cardActionDef{}
	var jsonCard, actionURL string

	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return decodedCard{}
			}
			richBytes = v
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			entry, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return decodedCard{}
			}
			b = b[m:]
			if k, act, ok := decodeCardActionEntry(entry); ok {
				actions[k] = act
			}
		case num == 8 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return decodedCard{}
			}
			headerBytes = v
			b = b[m:]
		case num == 20 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return decodedCard{}
			}
			jsonCard = s
			b = b[m:]
		case num == 21 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return decodedCard{}
			}
			resourceBytes = v
			b = b[m:]
		case num == 36 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return decodedCard{}
			}
			actionURL = strings.TrimSpace(s)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return decodedCard{}
			}
			b = b[m:]
		}
	}

	var out decodedCard
	var richUsers map[string]string
	if len(richBytes) > 0 {
		var rich pb.Rich
		if decode.Unmarshal(richBytes, &rich) == nil {
			out.buttons = extractRichCardButtons(&rich, actions)
			richUsers = extractRichCardUsers(&rich)
		}
	}
	hdrMeta := decodeCardHeaderMeta(headerBytes)
	if jsonCard != "" {
		images, users := decodeCardResources(resourceBytes)
		if len(richUsers) > 0 {
			if users == nil {
				users = richUsers
			} else {
				for k, v := range richUsers {
					if users[k] == "" {
						users[k] = v
					}
				}
			}
		}
		card, jsonBtns := parseJSONCardDoc(jsonCard, hdrMeta, images, users)
		if card != nil {
			out.card = card
			out.title = card.Title
			out.body = card.PlainText()
		}
		if len(out.buttons) == 0 {
			out.buttons = jsonBtns
		}
	}
	if len(out.buttons) == 0 && safeHTTPURL(actionURL) != "" && !isInternalCardAPI(actionURL) {
		out.buttons = []im.CardButton{{
			ID:      "open-card",
			Label:   "查看详情",
			OpenURL: safeHTTPURL(actionURL),
		}}
	}
	if len(out.buttons) > maxCardButtons {
		out.buttons = out.buttons[:maxCardButtons]
	}
	return out
}

func extractRichCardButtons(rich *pb.Rich, actions map[string]cardActionDef) []im.CardButton {
	nodes := rich.GetElements().GetNodes()
	if len(nodes) == 0 {
		return nil
	}
	var out []im.CardButton
	seen := map[string]bool{}
	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		if depth > 24 || seen[id] || len(out) >= maxCardButtons {
			return
		}
		seen[id] = true
		node := nodes[id]
		if node == nil {
			return
		}
		if node.Tag == 11 { // BUTTON
			btn := decodeButtonNode(id, node, nodes, actions)
			if btn.Label != "" {
				out = append(out, btn)
			}
			return
		}
		for _, child := range node.Children {
			walk(child, depth+1)
		}
	}
	for _, root := range rich.Roots {
		walk(root, 0)
	}
	return out
}

func decodeButtonNode(id string, node *pb.Element, nodes map[string]*pb.Element, actions map[string]cardActionDef) im.CardButton {
	var actionID, mode, confirmTitle, confirmText string
	var disabled bool
	b := node.Property
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return im.CardButton{}
			}
			actionID = s
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return im.CardButton{}
			}
			disabled = v != 0
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			cb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return im.CardButton{}
			}
			confirmTitle, confirmText = decodeButtonConfirm(cb)
			b = b[m:]
		case num == 6 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return im.CardButton{}
			}
			mode = strings.ToLower(strings.TrimSpace(s))
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return im.CardButton{}
			}
			b = b[m:]
		}
	}
	var labelParts []string
	var collectText func(cid string, depth int)
	collectText = func(cid string, depth int) {
		if depth > 8 {
			return
		}
		ch := nodes[cid]
		if ch == nil {
			return
		}
		if ch.Tag == 1 {
			var tv pb.TextValue
			if decode.Unmarshal(ch.Property, &tv) == nil && strings.TrimSpace(tv.Text) != "" {
				labelParts = append(labelParts, strings.TrimSpace(tv.Text))
			}
			return
		}
		for _, sub := range ch.Children {
			collectText(sub, depth+1)
		}
	}
	for _, cid := range node.Children {
		collectText(cid, 0)
	}
	label := strings.TrimSpace(strings.Join(labelParts, " "))
	if label == "" {
		return im.CardButton{}
	}
	style := ""
	switch mode {
	case "primary", "primary_filled":
		style = "primary"
	case "danger", "danger_filled", "carmine":
		style = "danger"
	}
	btn := im.CardButton{
		ID:           cmp.Or(actionID, id),
		Label:        label,
		Style:        style,
		Disabled:     disabled,
		ConfirmTitle: confirmTitle,
		ConfirmText:  confirmText,
	}
	if act, ok := actions[actionID]; ok {
		btn.OpenURL = act.openURL
		btn.Method = act.method
		if act.method == cardActionMethodGet || act.method == cardActionMethodPost || (act.method == 0 && act.openURL == "" && act.cmd == 0) {
			btn.ActionURL = act.actionURL
		}
		btn.Cmd = act.cmd
		btn.Payload = act.payload
		btn.Params = act.params
		btn.NeedUserID = act.needUserID
		btn.NeedMessageID = act.needMessageID
	}
	return btn
}

func extractRichCardUsers(rich *pb.Rich) map[string]string {
	var out map[string]string
	for _, el := range rich.GetElements().GetNodes() {
		if el == nil || el.Tag != 5 {
			continue
		}
		var at pb.Mention
		if decode.Unmarshal(el.Property, &at) == nil && at.User != "" && at.Label != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[at.User] = strings.TrimPrefix(strings.TrimSpace(at.Label), "@")
		}
	}
	return out
}

func decodeButtonConfirm(raw []byte) (title, text string) {
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return
			}
			title = strings.TrimSpace(s)
			raw = raw[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return
			}
			text = strings.TrimSpace(s)
			raw = raw[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return
			}
			raw = raw[m:]
		}
	}
	return
}

func decodeCardActionEntry(raw []byte) (string, cardActionDef, bool) {
	var key string
	var val []byte
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return "", cardActionDef{}, false
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return "", cardActionDef{}, false
			}
			key = s
			raw = raw[m:]
		case num == 2 && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return "", cardActionDef{}, false
			}
			val = b
			raw = raw[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return "", cardActionDef{}, false
			}
			raw = raw[m:]
		}
	}
	if key == "" || len(val) == 0 {
		return "", cardActionDef{}, false
	}
	var act cardActionDef
	for len(val) > 0 {
		num, typ, n := protowire.ConsumeTag(val)
		if n < 0 {
			break
		}
		val = val[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(val)
			if m < 0 {
				return key, act, true
			}
			act.actionURL = safeHTTPURL(s)
			val = val[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(val)
			if m < 0 {
				return key, act, true
			}
			act.method = int32(v)
			val = val[m:]
		case num == 3 && typ == protowire.BytesType:
			rb, m := protowire.ConsumeBytes(val)
			if m < 0 {
				return key, act, true
			}
			act.needUserID, act.needMessageID = decodeRequiredParams(rb)
			val = val[m:]
		case num == 4 && typ == protowire.BytesType:
			pbBytes, m := protowire.ConsumeBytes(val)
			if m < 0 {
				return key, act, true
			}
			act.params = decodeActionParams(pbBytes)
			val = val[m:]
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(val)
			if m < 0 {
				return key, act, true
			}
			act.cmd = int32(v)
			val = val[m:]
		case num == 6 && typ == protowire.BytesType:
			pktBytes, m := protowire.ConsumeBytes(val)
			if m < 0 {
				return key, act, true
			}
			pParams, payload := decodeActionPacket(pktBytes)
			if len(pParams) > 0 && len(act.params) == 0 {
				act.params = pParams
			}
			if len(payload) > 0 && len(payload) <= 64<<10 {
				act.payload = append([]byte(nil), payload...)
			}
			val = val[m:]
		case num == 7 && typ == protowire.BytesType:
			ub, m := protowire.ConsumeBytes(val)
			if m < 0 {
				return key, act, true
			}
			act.openURL = decodeActionOpenURL(ub)
			val = val[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, val)
			if m < 0 {
				return key, act, true
			}
			val = val[m:]
		}
	}
	return key, act, true
}

func decodeRequiredParams(raw []byte) (needUser, needMsg bool) {
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				break
			}
			if num == 3 {
				needUser = v != 0
			} else if num == 4 {
				needMsg = v != 0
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
	return
}

func decodeActionParams(raw []byte) map[string]string {
	var out map[string]string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 1 && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			var k, v string
			for len(entry) > 0 {
				en, et, enLen := protowire.ConsumeTag(entry)
				if enLen < 0 {
					break
				}
				entry = entry[enLen:]
				if et == protowire.BytesType && (en == 1 || en == 2) {
					s, sm := protowire.ConsumeString(entry)
					if sm < 0 {
						break
					}
					if en == 1 {
						k = s
					} else {
						v = s
					}
					entry = entry[sm:]
				} else {
					sm := protowire.ConsumeFieldValue(en, et, entry)
					if sm < 0 {
						break
					}
					entry = entry[sm:]
				}
			}
			if k != "" {
				if out == nil {
					out = map[string]string{}
				}
				out[k] = v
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

func decodeActionPacket(raw []byte) (map[string]string, []byte) {
	var params map[string]string
	var payload []byte
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		switch {
		case num == 2 && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return params, payload
			}
			params = decodeActionParams(b)
			raw = raw[m:]
		case num == 3 && typ == protowire.BytesType:
			b, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return params, payload
			}
			payload = b
			raw = raw[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return params, payload
			}
			raw = raw[m:]
		}
	}
	return params, payload
}

func decodeActionOpenURL(raw []byte) string {
	var fallback, pc string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if typ == protowire.BytesType && (num == 1 || num == 4) {
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				break
			}
			if num == 1 {
				fallback = s
			} else if num == 4 {
				pc = s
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
	return safeHTTPURL(cmp.Or(pc, fallback))
}

func isInternalCardAPI(raw string) bool {
	return im.IsInternalCardActionAPI(raw)
}

func safeHTTPURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	return ""
}

func parseJSONButton(m map[string]any, idx int) im.CardButton {
	prop := nodeProps(m)
	label := cleanCardText(extractPlainText(prop["text"]))
	if label == "" {
		label = cleanCardText(strField(prop, "content", "label"))
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return im.CardButton{}
	}
	style := strField(prop, "type", "style")
	switch strings.ToLower(style) {
	case "primary", "primary_filled":
		style = "primary"
	case "danger", "danger_filled":
		style = "danger"
	default:
		style = ""
	}
	disabled := boolField(prop, "disabled")
	openURL := strField(prop, "url")
	if mu, ok := prop["multi_url"].(map[string]any); ok {
		openURL = cmp.Or(strField(mu, "pc_url", "pcURL"), strField(mu, "url"), openURL)
	}
	if acts, ok := prop["actions"].([]any); ok && openURL == "" {
		for _, item := range acts {
			if am, ok := item.(map[string]any); ok {
				if inner, ok := am["action"].(map[string]any); ok {
					if u := cmp.Or(strField(inner, "pcURL", "pc_url"), strField(inner, "url"), strField(inner, "iosURL", "androidURL")); u != "" {
						openURL = u
						break
					}
				}
			}
		}
	}
	if behaviors, ok := prop["behaviors"].([]any); ok && openURL == "" {
		for _, item := range behaviors {
			if bm, ok := item.(map[string]any); ok {
				if t, _ := bm["type"].(string); t == "open_url" {
					openURL = cmp.Or(strField(bm, "pc_url", "pcURL"), strField(bm, "default_url", "url"))
					break
				}
			}
		}
	}
	var confirmTitle, confirmText string
	if cf, ok := prop["confirm"].(map[string]any); ok {
		confirmTitle = cleanCardText(extractPlainText(cf["title"]))
		confirmText = cleanCardText(extractPlainText(cf["text"]))
	}
	id := cmp.Or(strField(prop, "element_id"), strField(m, "id"))
	if id == "" {
		id = "btn-" + string(rune('a'+idx%26))
	}
	return im.CardButton{
		ID:           id,
		Label:        label,
		Style:        style,
		Disabled:     disabled,
		OpenURL:      safeHTTPURL(openURL),
		ConfirmTitle: strings.TrimSpace(confirmTitle),
		ConfirmText:  strings.TrimSpace(confirmText),
	}
}

// TriggerCardAction invokes either a gateway CardAction command (LARK_COMMAND)
// or an HTTP GET/POST CardAction callback (e.g. /lark/card/api/actionv2) and
// attempts to read back the updated card message.
func (c *Client) TriggerCardAction(ctx context.Context, m im.Message, btn im.CardButton) (im.Message, error) {
	if c.user.ID == "" || !validID(m.ID) {
		return im.Message{}, ErrAccount
	}
	if !c.user.CanSend {
		return im.Message{}, ErrReadOnly
	}
	if btn.Cmd > 0 {
		return c.triggerGatewayCardAction(ctx, m, btn)
	}
	if btn.ActionURL != "" {
		return c.triggerHTTPCardAction(ctx, m, btn)
	}
	return im.Message{}, errors.New("unsupported card action")
}

func isAllowedGatewayCardCmd(cmd int32) bool {
	if cmd < 1000 {
		return false
	}
	switch cmd {
	case PutMessage, EditMessage, RecallMessage,
		PutReaction, DeleteReaction, PutReadMessages,
		PutChat, PatchGroupChat, PatchChatSetting, PutChatChatter, DeleteChatChatter,
		PutShortcuts, DeleteShortcuts, ConfirmDeleteFeedCards:
		return false
	}
	return true
}

func (c *Client) triggerGatewayCardAction(ctx context.Context, m im.Message, btn im.CardButton) (im.Message, error) {
	if (btn.Method != 0 && btn.Method != cardActionMethodCmd) || !isAllowedGatewayCardCmd(btn.Cmd) {
		return im.Message{}, errors.New("unsupported gateway card command")
	}
	// Build CardAction.Parameters
	var paramsBytes []byte
	if len(btn.Params) > 0 {
		keys := make([]string, 0, len(btn.Params))
		for k := range btn.Params {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			var entry []byte
			entry = protowire.AppendTag(entry, 1, protowire.BytesType)
			entry = protowire.AppendString(entry, k)
			entry = protowire.AppendTag(entry, 2, protowire.BytesType)
			entry = protowire.AppendString(entry, btn.Params[k])
			paramsBytes = protowire.AppendTag(paramsBytes, 1, protowire.BytesType)
			paramsBytes = protowire.AppendBytes(paramsBytes, entry)
		}
	}
	if btn.NeedUserID {
		paramsBytes = protowire.AppendTag(paramsBytes, 4, protowire.BytesType)
		paramsBytes = protowire.AppendString(paramsBytes, c.user.ID)
	}
	if btn.NeedMessageID {
		paramsBytes = protowire.AppendTag(paramsBytes, 5, protowire.BytesType)
		paramsBytes = protowire.AppendString(paramsBytes, m.ID)
	}

	// Build CardActionPacket: cid(1), parameters(2), payload(3)
	var pkt []byte
	pkt = protowire.AppendTag(pkt, 1, protowire.BytesType)
	pkt = protowire.AppendString(pkt, rand.Text())
	if len(paramsBytes) > 0 {
		pkt = protowire.AppendTag(pkt, 2, protowire.BytesType)
		pkt = protowire.AppendBytes(pkt, paramsBytes)
	}
	if len(btn.Payload) > 0 {
		pkt = protowire.AppendTag(pkt, 3, protowire.BytesType)
		pkt = protowire.AppendBytes(pkt, btn.Payload)
	}

	if _, _, err := c.callRaw(ctx, btn.Cmd, pkt, true); err != nil {
		return im.Message{}, err
	}
	if refreshed, err := c.MessageByID(ctx, m.ID); err == nil && refreshed.ID == m.ID {
		return refreshed, nil
	}
	return m, nil
}

var allowLoopbackCardAction bool

func trustedCardActionHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "http" {
		return allowLoopbackCardAction && (host == "127.0.0.1" || host == "localhost")
	}
	if u.Scheme != "https" {
		return false
	}
	return host == "feishu.cn" || strings.HasSuffix(host, ".feishu.cn") ||
		host == "larksuite.com" || strings.HasSuffix(host, ".larksuite.com") ||
		host == "larkoffice.com" || strings.HasSuffix(host, ".larkoffice.com")
}

func (c *Client) triggerHTTPCardAction(ctx context.Context, m im.Message, btn im.CardButton) (im.Message, error) {
	if c.actionHTTP == nil {
		return im.Message{}, errors.New("card HTTP client unavailable")
	}
	if !trustedCardActionHost(btn.ActionURL) {
		return im.Message{}, errors.New("untrusted card action host")
	}
	var req *http.Request
	var err error
	if btn.Method == cardActionMethodGet {
		u, parseErr := url.Parse(btn.ActionURL)
		if parseErr != nil {
			return im.Message{}, parseErr
		}
		q := u.Query()
		if btn.NeedUserID {
			q.Set("uid", c.user.ID)
		}
		if btn.NeedMessageID {
			q.Set("mid", m.ID)
		}
		for k, v := range btn.Params {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	} else {
		common := map[string]string{}
		if btn.NeedUserID {
			common["uid"] = c.user.ID
		}
		if btn.NeedMessageID {
			common["mid"] = m.ID
		}
		action := map[string]string{}
		for k, v := range btn.Params {
			action[k] = v
		}
		bodyBytes, mErr := json.Marshal(map[string]any{
			"common": common,
			"action": action,
		})
		if mErr != nil {
			return im.Message{}, mErr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, btn.ActionURL, bytes.NewReader(bodyBytes))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	if err != nil {
		return im.Message{}, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("locale", "zh_CN")
	req.Header.Set("x-lgw-locale", "zh_CN")
	if c.actionCSRF != nil {
		if token := strings.TrimSpace(c.actionCSRF()); token != "" {
			req.Header.Set("x-csrf-token", token)
		}
	}
	httpClient := *c.actionHTTP
	httpClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !trustedCardActionHost(next.URL.String()) {
			return errors.New("blocked untrusted card redirect")
		}
		return nil
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return im.Message{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return im.Message{}, fmt.Errorf("卡片操作失败（HTTP %d）", res.StatusCode)
	}
	if len(raw) > 0 {
		var envelope struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(raw, &envelope) == nil && envelope.Code != 0 {
			if msg := strings.TrimSpace(envelope.Msg); msg != "" {
				return im.Message{}, errors.New(msg)
			}
			return im.Message{}, fmt.Errorf("卡片操作失败（错误码 %d）", envelope.Code)
		}
	}
	// Give the server a brief moment to commit the card update before pulling back.
	select {
	case <-time.After(300 * time.Millisecond):
	case <-ctx.Done():
	}
	if refreshed, err := c.MessageByID(ctx, m.ID); err == nil && refreshed.ID == m.ID {
		return refreshed, nil
	}
	return m, nil
}
