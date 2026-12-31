package desktop

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

var (
	ErrBotGateClosed  = errors.New("飞简未开启 AI 值守门控，请在偏好设置中手动打开")
	ErrBotNotLive     = errors.New("当前处于离线预览模式，无法发送真实消息")
	ErrBotUnknownChat = errors.New("目标会话未加载，请先在飞简中刷新会话列表")
	ErrBotCannotSend  = errors.New("当前账号或会话暂不允许发送消息")
	ErrBotEmptyText   = errors.New("回复内容不能为空")
)

// IncomingEvent describes a newly received live inbound message emitted to
// local IPC watchers. It carries only metadata and plain text content.
type IncomingEvent struct {
	Mode        string
	ChatID      string
	ChatName    string
	ChatType    int
	IsDirect    bool
	IsSelfChat  bool
	MsgID       string
	MsgType     int
	SenderID    string
	SenderName  string
	SenderIsBot bool
	Content     string
	Links       []string
	Created     int64
	RootID      string
	ParentID    string
	ThreadID    string
	ThreadOnly  bool
	AtMe        bool
	AtAll       bool
	FromSelf    bool
	Muted       bool
}

func (a *App) BotReplyGate() bool {
	return a.botReplyGate
}

func (a *App) SetBotReplyGate(on bool) {
	if a.botReplyGate == on {
		return
	}
	a.botReplyGate = on
	if a.OnBotGateChanged != nil {
		a.OnBotGateChanged(on)
	}
}

// classifyMention separates a genuine personal @mention from a broadcast @all
// notice so automated watchers never wake up on group-wide announcements.
func classifyMention(m im.Message, selfID string) (atMe, atAll bool) {
	atAll = m.MentionAll
	explicitMe := false
	hasMentionFragment := false
	for _, f := range m.Fragments {
		if f.MentionID == "" {
			continue
		}
		hasMentionFragment = true
		if strings.EqualFold(f.MentionID, "all") {
			atAll = true
			continue
		}
		if selfID != "" && f.MentionID == selfID {
			explicitMe = true
		}
	}
	if !atAll {
		plain := im.MentionText(m.Content)
		if strings.Contains(plain, "@所有人") || strings.Contains(plain, "@All") {
			atAll = true
		}
	}
	if explicitMe {
		return true, atAll
	}
	if m.Mentioned {
		if atAll {
			// Without an explicit fragment targeting selfID, treat @所有人 as broadcast only.
			return false, true
		}
		if hasMentionFragment && selfID != "" {
			// Mention fragments exist but none matched selfID.
			return false, false
		}
		return true, false
	}
	return false, atAll
}

func (a *App) rememberEmittedMsg(msgID string) bool {
	if msgID == "" {
		return false
	}
	if slices.Contains(a.emittedMsgs, msgID) {
		return false
	}
	a.emittedMsgs = append(a.emittedMsgs, msgID)
	if len(a.emittedMsgs) > 128 {
		a.emittedMsgs = a.emittedMsgs[len(a.emittedMsgs)-128:]
	}
	return true
}

func (a *App) emitIncoming(m im.Message, threadOnly bool) {
	if a.OnIncomingMessage == nil || m.Removed || m.ID == "" {
		return
	}
	if m.Direction != "in" && m.Direction != "out" {
		return
	}
	content := strings.TrimSpace(im.MentionText(m.Content))
	// Never re-emit our own AI-signed replies.
	if m.Direction == "out" && strings.Contains(content, "— 本次消息来自") {
		return
	}
	mode := "preview"
	selfID := ""
	selfName := ""
	isSelfChat := false
	chatName := m.ChatName
	chatType := m.ChatType
	muted := false
	if a.live != nil {
		mode = "live"
		selfID = a.live.account.ID
		selfName = strings.TrimSpace(a.live.account.Name)
		if selfName == "" {
			selfName = strings.TrimSpace(a.members.people[selfID].Name)
		}
		if t := a.live.inbox[m.ChatID]; t != nil {
			if chatName == "" {
				chatName = t.chat.Name
			}
			if chatType == 0 {
				chatType = t.chat.Type
			}
			isSelfChat = t.selfChat()
		}
	}
	if p := a.people[m.ChatID]; p != nil {
		if p.name != "" {
			chatName = p.name
		}
		muted = p.muted
	}
	atMe, atAll := classifyMention(m, selfID)
	if m.Direction == "out" {
		if !atMe && selfName != "" && strings.Contains(content, "@"+selfName) {
			atMe = true
		}
		// Only emit outbound messages when the user explicitly @mentions themselves.
		if !atMe {
			return
		}
	}
	if !a.rememberEmittedMsg(m.ID) {
		return
	}
	senderName := a.resolvedSender(m)
	if senderName == "" {
		senderName = m.SenderName
	}
	if m.Direction == "out" && selfName != "" {
		senderName = selfName
	}
	senderIsBot := false
	if m.From != "" {
		senderIsBot = a.members.people[m.From].IsBot
	}
	a.OnIncomingMessage(IncomingEvent{
		Mode:        mode,
		ChatID:      m.ChatID,
		ChatName:    chatName,
		ChatType:    chatType,
		IsDirect:    chatType == im.Direct,
		IsSelfChat:  isSelfChat,
		MsgID:       m.ID,
		MsgType:     m.Type,
		SenderID:    m.From,
		SenderName:  senderName,
		SenderIsBot: senderIsBot,
		Content:     content,
		Links:       im.ExtractLinks(m),
		Created:     m.Created,
		RootID:      m.Root,
		ParentID:    m.Parent,
		ThreadID:    m.ThreadID,
		ThreadOnly:  threadOnly || isTopicOnlyMessage(m),
		AtMe:        atMe,
		AtAll:       atAll,
		FromSelf:    m.Direction == "out",
		Muted:       muted,
	})
}

// SendBotReply queues a gated reply through Finch's native outbox without
// touching the user's in-progress composer draft.
func (a *App) SendBotReply(chatID, replyTo, rootID string, inThread bool, text string) error {
	if !a.botReplyGate {
		return ErrBotGateClosed
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrBotEmptyText
	}
	if a.live == nil {
		return ErrBotNotLive
	}
	chatID = strings.TrimSpace(chatID)
	t := a.live.inbox[chatID]
	if t == nil {
		return ErrBotUnknownChat
	}
	if !a.live.canSend(chatID) {
		return ErrBotCannotSend
	}
	draft := protocol.Draft{
		Text:   text,
		Parent: strings.TrimSpace(replyTo),
	}
	if inThread && strings.TrimSpace(rootID) != "" {
		draft.Root = strings.TrimSpace(rootID)
		draft.Parent = cmp.Or(strings.TrimSpace(replyTo), draft.Root)
		draft.InThread = true
	}
	a.enqueueText(t, nil, draft)
	return nil
}

// SendBotReaction adds or removes a reaction on a message while the manual AI
// gate is open, without requiring the target chat to be the active window tab.
func (a *App) SendBotReaction(chatID, msgID, emoji string, remove bool) error {
	if !a.botReplyGate {
		return ErrBotGateClosed
	}
	chatID = strings.TrimSpace(chatID)
	msgID = strings.TrimSpace(msgID)
	emoji = strings.TrimSpace(emoji)
	if chatID == "" || msgID == "" || emoji == "" {
		return ErrBotEmptyText
	}
	if a.live == nil {
		return ErrBotNotLive
	}
	t := a.live.inbox[chatID]
	if t == nil {
		return ErrBotUnknownChat
	}
	if !a.live.canSend(chatID) || a.live.actions == nil {
		return ErrBotCannotSend
	}
	l := a.live
	chat := t.chat
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
		defer cancel()
		err := l.actions.React(ctx, chat, msgID, emoji, remove)
		return func() {
			l.observeAccess(err)
			if err != nil {
				return
			}
			if a.active == chat.ID {
				a.chat.responses.invalidate(msgID)
			} else if cur := l.inbox[chat.ID]; cur != nil && cur.summary.id == msgID {
				cur.summary = reactionSummary{}
			}
		}
	})
	return nil
}
