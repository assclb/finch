package desktop

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type threadChatFetcher interface {
	ChatByID(context.Context, string) (protocol.Chat, error)
}

type threadMessageFetcher interface {
	MessageByID(context.Context, string) (im.Message, error)
}

func isThreadFeedID(id string) bool {
	return strings.HasPrefix(id, protocol.ThreadFeedIDPrefix)
}

func (a *App) threadFeedOf(id string) *protocol.ThreadFeed {
	if a.live == nil || !isThreadFeedID(id) {
		return nil
	}
	if t := a.live.inbox[id]; t != nil {
		return t.chat.ThreadFeed
	}
	return nil
}

func (a *App) isThreadFeedActive(id string) bool {
	tf := a.threadFeedOf(id)
	if tf == nil || a.pane.name != "话题" {
		return false
	}
	return a.pane.topic.key == messageRef{Chat: tf.ParentChatID, ID: tf.RootMessageID}
}

func (a *App) isTopicActive(chatID, rootID string) bool {
	if a.pane.name != "话题" || a.pane.topic.key != (messageRef{Chat: chatID, ID: rootID}) || a.display.asset != nil || a.preview != 0 || a.hidden {
		return false
	}
	if a.WindowFocused != nil && !a.WindowFocused() {
		return false
	}
	return true
}

func (a *App) threadFeedAvatar(c *ui.Context, size float32) {
	pal := colors(c)
	ui.Box(c).Size(size, size).Radius(11).Shrink(0).Center().Background(pal.selected).Children(func() {
		symbol(c, "text.bubble.fill", size*0.48, pal.blue)
	})
}

func (a *App) threadFeedMenu(id string) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		if menu.Item("打开话题").Chosen() {
			a.openThreadFeed(id)
		}
		if p := a.people[id]; p != nil && p.unread > 0 && menu.Item("标为已读").Chosen() {
			p.setUnread(0)
			if tf := a.threadFeedOf(id); tf != nil {
				a.markThreadFeedRead(id, tf, true)
			}
		}
	}
}

func (a *App) markThreadFeedRead(feedID string, tf *protocol.ThreadFeed, manual bool) {
	l := a.live
	if l == nil || tf == nil || (!manual && !a.shouldAutoRead(tf.ParentChatID)) {
		return
	}
	if l.actions == nil || !l.canSend(tf.ParentChatID) {
		return
	}
	t := l.inbox[feedID]
	if t == nil || t.last.ID == "" || t.last.Direction != "in" || t.last.Removed {
		return
	}
	parentThread := l.inbox[tf.ParentChatID]
	if parentThread == nil {
		return
	}
	parentChat := parentThread.chat
	lastID := t.last.ID
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		_, _ = l.actions.ReadThrough(ctx, parentChat, 0, []string{lastID})
		return func() {}
	})
}

func (a *App) openThreadFeed(id string) {
	l := a.live
	tf := a.threadFeedOf(id)
	if l == nil || tf == nil {
		return
	}
	wasUnread := false
	if p := a.people[id]; p != nil && p.unread > 0 {
		wasUnread = true
		p.setUnread(0)
	}
	parentID := tf.ParentChatID
	bootstrapping := false
	if l.inbox[parentID] == nil {
		// Parent group is not yet in the loaded feed window; bootstrap an entry
		// and fetch its metadata in the background so opening the topic never blocks.
		parentName := cmp.Or(tf.ParentName, "群聊")
		parentChat := protocol.Chat{
			ID:      parentID,
			Name:    parentName,
			SelfID:  l.account.ID,
			Type:    im.Group,
			Members: 2,
		}
		l.inbox[parentID] = &thread{chat: parentChat}
		a.people[parentID] = &contact{name: parentName, members: 2}
		a.restorePending(parentID)
		if fetcher, ok := l.api.(threadChatFetcher); ok {
			bootstrapping = true
			l.job(func() func() {
				ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
				defer cancel()
				ch, err := fetcher.ChatByID(ctx, parentID)
				return func() {
					if err != nil || ch.ID != parentID {
						if a.active == parentID {
							a.fetch("")
						}
						return
					}
					if cur := l.inbox[parentID]; cur != nil {
						if cur.chat.Position > ch.Position {
							ch.Position = cur.chat.Position
						}
						ch.HasMessages = ch.HasMessages || cur.chat.HasMessages || ch.Position > 0
						cur.chat = ch
						if a.active == parentID && !cur.loaded {
							a.fetch("")
						}
					}
					if cp := a.people[parentID]; cp != nil {
						if ch.Name != "" {
							cp.name = ch.Name
						}
						cp.members = max(2, ch.Members)
						cp.description, cp.announcement = ch.Description, ch.Announcement
						cp.external = ch.External
					}
				}
			})
		}
	}
	if wasUnread {
		a.markThreadFeedRead(id, tf, false)
	}

	if a.active != parentID {
		if err := a.open(parentID); err != nil {
			a.problem = "打开话题所在群聊失败，请重试"
			return
		}
		if !bootstrapping {
			a.fetch("")
		}
	}

	key := messageRef{Chat: parentID, ID: tf.RootMessageID}
	p := a.people[parentID]
	if p.topicDrafts == nil {
		p.topicDrafts = map[string]*topicDraft{}
	}
	d := p.topicDrafts[tf.RootMessageID]
	if d == nil {
		d = &topicDraft{Parent: tf.RootMessageID}
	}

	a.selectPanel("话题")
	p.topicDrafts[tf.RootMessageID] = d
	a.pane.topic = topicPanel{key: key, draft: d, remoteNextEnd: -1, remoteRetryEnd: -1, feed: ui.ListState{FollowEnd: true}}
	a.loadTopic()

	// If the topic's root message is older than locally cached history, bootstrap
	// a synthetic root so TopicReplies loads immediately, then fetch the real root.
	needRootFetch := a.pane.topic.root.ID == "" || a.pane.topic.root.ThreadID == ""
	if a.pane.topic.root.ID == "" {
		a.pane.topic.root = im.Message{
			ID:            tf.RootMessageID,
			ChatID:        parentID,
			ChatName:      cmp.Or(tf.ParentName, p.name),
			ChatType:      im.Group,
			Direction:     "in",
			Type:          4,
			Scope:         "topic",
			Anchor:        tf.ThreadID,
			ThreadID:      tf.ThreadID,
			ThreadReplies: tf.ReplyCount,
			ThreadEnd:     tf.LastPos,
			Content:       cmp.Or(tf.Subtitle, "正在加载原消息…"),
			Created:       tf.UpdateTime,
		}
	} else {
		if a.pane.topic.root.ThreadID == "" || a.pane.topic.root.ThreadID == "0" {
			a.pane.topic.root.ThreadID = tf.ThreadID
		}
		if a.pane.topic.root.Scope != "topic" {
			a.pane.topic.root.Scope = "topic"
			a.pane.topic.root.Anchor = cmp.Or(a.pane.topic.root.Anchor, tf.ThreadID)
		}
		if tf.LastPos > a.pane.topic.root.ThreadEnd {
			a.pane.topic.root.ThreadEnd = tf.LastPos
		}
		if tf.ReplyCount > a.pane.topic.root.ThreadReplies {
			a.pane.topic.root.ThreadReplies = tf.ReplyCount
		}
	}

	a.pane.topic.feed.ScrollToEnd()
	a.loadRemoteTopic()

	if needRootFetch {
		if fetcher, ok := l.api.(threadMessageFetcher); ok {
			rootID := tf.RootMessageID
			threadID := tf.ThreadID
			replyCount := tf.ReplyCount
			lastPos := tf.LastPos
			l.job(func() func() {
				ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
				defer cancel()
				fetched, err := fetcher.MessageByID(ctx, rootID)
				return func() {
					if err != nil || fetched.ID != rootID {
						return
					}
					if fetched.ChatID == "" {
						fetched.ChatID = parentID
					}
					if fetched.ChatType == 0 {
						fetched.ChatType = im.Group
					}
					if fetched.ThreadID == "" || fetched.ThreadID == "0" {
						fetched.ThreadID = threadID
					}
					fetched.Scope, fetched.Anchor = "topic", cmp.Or(fetched.ThreadID, rootID)
					if replyCount > fetched.ThreadReplies {
						fetched.ThreadReplies = replyCount
					}
					if lastPos > fetched.ThreadEnd {
						fetched.ThreadEnd = lastPos
					}
					if a.active != parentID && !slices.Contains(l.recent, parentID) {
						return
					}
					if !slices.Contains(l.recent, parentID) {
						_ = a.retainChat(parentID)
					}
					_, _ = a.syncHistory([]im.Message{fetched})
					if a.pane.name == "话题" && a.pane.topic.key == key {
						a.loadTopic()
						if a.pane.topic.root.ID == rootID && !a.pane.topic.loading && !a.pane.topic.fetched {
							a.loadRemoteTopic()
						}
					}
				}
			})
		}
	}
}

func (a *App) findThreadFeedEntry(m im.Message) (string, *thread) {
	l := a.live
	if l == nil {
		return "", nil
	}
	if m.ThreadID != "" && m.ThreadID != "0" {
		id := protocol.ThreadFeedIDPrefix + m.ThreadID
		if t := l.inbox[id]; t != nil && t.chat.ThreadFeed != nil {
			return id, t
		}
	}
	if m.Root != "" && m.Root != "0" {
		for id, t := range l.inbox {
			if t != nil && t.chat.ThreadFeed != nil && t.chat.ThreadFeed.ParentChatID == m.ChatID && t.chat.ThreadFeed.RootMessageID == m.Root {
				return id, t
			}
		}
	}
	return "", nil
}

func (a *App) ensureThreadFeedEntry(m im.Message) (string, *thread) {
	if id, t := a.findThreadFeedEntry(m); t != nil {
		return id, t
	}
	l := a.live
	if l == nil {
		return "", nil
	}
	threadID := cmp.Or(m.ThreadID, m.Root)
	if threadID == "" || threadID == "0" || m.ChatID == "" {
		return "", nil
	}
	rootID := cmp.Or(m.Root, threadID)
	parentName := ""
	if p := a.people[m.ChatID]; p != nil {
		parentName = p.name
	}
	subtitle := ""
	if root, err := a.db.Get(m.ChatID, rootID); err == nil && root.ID == rootID {
		subtitle = strings.Join(strings.Fields(im.MentionText(root.Content)), " ")
	}
	displayName := cmp.Or(subtitle, parentName, "群聊话题")
	feedID := protocol.ThreadFeedIDPrefix + threadID
	chat := protocol.Chat{
		ID:       feedID,
		Name:     displayName,
		SelfID:   l.account.ID,
		Type:     im.TopicGroup,
		Members:  2,
		Thread:   true,
		ThreadFeed: &protocol.ThreadFeed{
			ThreadID:      threadID,
			ParentChatID:  m.ChatID,
			ParentName:    parentName,
			RootMessageID: rootID,
			Subtitle:      subtitle,
			UpdateTime:    m.Created,
		},
	}
	t := &thread{chat: chat}
	l.inbox[feedID] = t
	a.people[feedID] = &contact{name: displayName, members: 2}
	a.chats = append([]storage.ChatSummary{{ID: feedID, Name: displayName, Type: im.TopicGroup}}, a.chats...)
	return feedID, t
}

func (a *App) bumpThreadFeedRow(feedID string, t *thread, m im.Message, isNew bool) {
	t.last = sidebarMessage(m)
	if tf := t.chat.ThreadFeed; tf != nil {
		if m.Created > tf.UpdateTime {
			tf.UpdateTime = m.Created
		}
		if isNew {
			tf.ReplyCount++
			tf.LastPos++
		}
	}
	idx := slices.IndexFunc(a.chats, func(row storage.ChatSummary) bool { return row.ID == feedID })
	if idx < 0 {
		a.chats = append([]storage.ChatSummary{{ID: feedID, Name: t.chat.Name, Type: im.TopicGroup, Last: t.last}}, a.chats...)
		return
	}
	row := a.chats[idx]
	row.Last = t.last
	if idx > 0 {
		copy(a.chats[1:idx+1], a.chats[:idx])
		a.chats[0] = row
	} else {
		a.chats[0] = row
	}
}

// handleThreadPush routes incoming or outgoing topic-only messages into the
// participated MSG_THREAD card in the left feed list, bumping it to top and
// delivering desktop notifications for unread replies.
func (a *App) handleThreadPush(m im.Message, removed map[messageRef]bool) {
	if a.live == nil || m.Removed || removed[ref(m)] {
		return
	}
	feedID, t := a.findThreadFeedEntry(m)
	if t == nil {
		// Promote into sidebar if the user participated (sent a reply) or was @mentioned in a topic.
		if m.Direction == "out" || m.Mentioned {
			feedID, t = a.ensureThreadFeedEntry(m)
		}
	}
	if t == nil || t.chat.ThreadFeed == nil {
		return
	}
	tf := t.chat.ThreadFeed
	isNew := m.ID != "" && m.ID != t.last.ID
	if !isNew && m.Updated <= t.last.Updated {
		return
	}
	a.bumpThreadFeedRow(feedID, t, m, isNew)
	viewing := a.isTopicActive(m.ChatID, tf.RootMessageID)
	if viewing {
		a.loadTopic()
		a.pane.topic.feed.ScrollToEnd()
		return
	}
	if isNew && m.Direction == "out" {
		a.emitIncoming(m, true)
	}
	if isNew && m.Direction == "in" {
		a.emitIncoming(m, true)
		p := a.people[feedID]
		if p != nil && !slices.ContainsFunc(p.notices, func(n notice) bool { return n.ID == m.ID }) {
			p.unread++
			a.live.readVersion++
			t.readVersion = a.live.readVersion
			p.notices = append(p.notices, notice{ID: m.ID, Mention: m.Mentioned, seq: a.live.readVersion})
			if len(p.notices) > 100 {
				p.notices = slices.Delete(p.notices, 0, 1)
			}
			a.deliverNotice(p, m)
		}
	}
}
