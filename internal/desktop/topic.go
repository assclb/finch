package desktop

import (
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// Only Text and Parent are saved, and only by the local preview.
type topicDraft struct {
	Text, Parent    string
	mentions        []im.Mention
	mentionOpen     bool
	mentionPrefix   string
	mentionQuery    string
	mentionIndex      int
	mentionConfirm    bool
	syncToChat        bool
	attachments       []*localAsset
	pendingFiles      []*localAsset
	pendingText       string
	pendingMentions   []im.Mention
	pendingReply      string
	pendingSyncToChat bool
	attempt         sendAttempt
	sending         bool
	problem         string
}

func (d *topicDraft) addMention(who colleague) {
	for _, m := range d.mentions {
		if m.UserID == who.id {
			return
		}
	}
	d.mentions = append(d.mentions, im.Mention{Name: who.name, UserID: who.id})
}

func (d *topicDraft) dismissMention() {
	d.mentionOpen = false
	d.mentionPrefix = ""
	d.mentionQuery = ""
	d.mentionIndex = 0
	d.mentionConfirm = false
}

type topicPanel struct {
	key                            messageRef
	root, parent                   im.Message
	parents                        map[string]im.Message
	draft                          *topicDraft
	page                           storage.Page
	cursors                        []*storage.Cursor
	revision                       uint64
	feed                           ui.ListState
	loadError                      string
	remoteNextEnd                  int
	remoteRetryEnd                 int
	loading, remoteFailed, fetched bool
}

func (a *App) topicEligible(m im.Message) bool {
	return !m.Removed && m.Type != im.SystemMessage && a.active == m.ChatID && a.people[m.ChatID].members > 1 && !a.selection.multi
}

func (a *App) openTopic(m im.Message) {
	if !a.topicEligible(m) {
		return
	}
	root := m.ID
	if m.IsTopicReply() {
		root = m.Root
	}
	key := messageRef{m.ChatID, root}
	if a.pane.name == "话题" && a.pane.topic.key == key && a.pane.topic.draft != nil {
		if a.pane.topic.draft.Parent != m.ID && m.IsTopicReply() {
			a.pane.topic.draft.Parent = m.ID
		}
		a.loadTopic()
		return
	}
	p := a.people[key.Chat]
	if p == nil {
		return
	}
	if p.topicDrafts == nil {
		p.topicDrafts = map[string]*topicDraft{}
	}
	d := p.topicDrafts[root]
	if d == nil {
		d = &topicDraft{Parent: m.ID}
	}
	a.showTopic(key, d)
}

func (a *App) showTopic(key messageRef, d *topicDraft) {
	a.selectPanel("话题")
	if p := a.people[key.Chat]; p != nil {
		if p.topicDrafts == nil {
			p.topicDrafts = map[string]*topicDraft{}
		}
		p.topicDrafts[key.ID] = d
	}
	a.pane.topic = topicPanel{key: key, draft: d, remoteNextEnd: -1, remoteRetryEnd: -1, feed: ui.ListState{FollowEnd: true}}
	a.loadTopic()
	a.pane.topic.feed.ScrollToEnd()
	a.loadRemoteTopic()
}

func (a *App) closeTopic() {
	t := &a.pane.topic
	if d := t.draft; d != nil && !d.sending && strings.TrimSpace(d.Text) == "" && len(d.attachments) == 0 {
		if p := a.people[t.key.Chat]; p != nil && p.topicDrafts[t.key.ID] == d {
			delete(p.topicDrafts, t.key.ID)
		}
	}
}

func (a *App) loadTopic() {
	t := &a.pane.topic
	t.revision = a.db.Revision()
	t.loadError = ""
	if got, err := a.db.Get(t.key.Chat, t.key.ID); err == nil && got.ID != "" {
		t.root = got
	} else if t.root.ChatID != t.key.Chat || t.root.ID != t.key.ID {
		t.root = im.Message{}
	}
	t.parent = im.Message{}
	if t.draft.Parent != t.key.ID {
		m, e := a.db.Get(t.key.Chat, t.draft.Parent)
		if e == nil && !m.Removed && m.IsTopicReply() && m.Root == t.key.ID {
			t.parent = m
		}
	}
	var before *storage.Cursor
	if n := len(t.cursors); n > 0 {
		before = t.cursors[n-1]
	}
	page, parents, err := a.db.TopicReplies(t.key.Chat, t.key.ID, before)
	t.parents = parents
	if err != nil {
		t.loadError = "读取话题失败，请重新打开"
	}
	t.page = page
}

func (a *App) topicBlocked() string {
	t := &a.pane.topic
	switch {
	case t.loadError != "":
		return t.loadError
	case t.root.ID == "":
		return "原消息尚未加载，请先加载更早消息"
	case t.root.Removed:
		return "原消息已撤回，无法继续回复"
	case t.draft.Parent != t.key.ID && t.parent.ID == "":
		return "回复对象已失效，请改为回复原消息"
	}
	if l := a.live; l != nil {
		_, ok := l.api.(draftSender)
		if !ok || !l.canSend(t.key.Chat) {
			return "当前连接仅可查看话题"
		}
	}
	return ""
}

func (a *App) pasteTopic(svc ui.Services) bool {
	if !a.canAttach() || a.pane.name != "话题" || a.pane.topic.draft == nil {
		return false
	}
	d := svc.ReadClipboardData(transfer.FileList, transfer.PNG)
	if _, err := d.Read(transfer.FileList); err == nil {
		if paths, _ := d.Files(); len(paths) > 0 {
			a.attachTopic(a.pane.topic.key, paths, nil, false)
			return true
		}
	}
	if data, err := d.Read(transfer.PNG); err == nil && len(data) > 0 {
		a.attachTopic(a.pane.topic.key, nil, data, false)
		return true
	}
	return false
}

func (a *App) attachTopic(key messageRef, paths []string, data []byte, asFile bool) {
	p := a.people[key.Chat]
	if p == nil || !a.canAttach() {
		return
	}
	d := p.topicDrafts[key.ID]
	if d == nil {
		return
	}
	paths = slices.Clone(paths)
	if a.media.done != nil {
		if len(paths) > 0 || len(data) > 0 {
			if !a.enqueueAttach(attachRequest{
				chatID:    key.Chat,
				topicRoot: key.ID,
				paths:     paths,
				data:      slices.Clone(data),
				asFile:    asFile,
			}) {
				d.problem = "待处理附件队列已满，请稍候再粘贴"
			}
		} else {
			d.problem = "请等当前附件处理完成"
		}
		return
	}
	pick := a.PickFiles
	remaining, budget := maxDraftFiles-len(d.attachments), maxSessionBytes-a.media.used
	a.mediaJob("正在准备附件…", func() func() {
		fail := func(msg string) func() { return func() { d.problem = msg } }
		if len(data) > 0 {
			paths = []string{""}
		} else if len(paths) == 0 {
			if pick == nil {
				return fail("无法打开文件选择器")
			}
			var err error
			paths, err = pick(!asFile)
			if err != nil {
				return fail("无法选择文件")
			}
		}
		if len(paths) > remaining {
			return fail("每条草稿最多添加 8 个附件")
		}
		var files []*localAsset
		for _, path := range paths {
			f, err := a.media.spool.importOne(path, data, asFile, budget)
			if err != nil {
				for _, item := range files {
					item.discard()
				}
				return fail(err.Error())
			}
			budget -= f.ref.Size
			files = append(files, f)
		}
		return func() {
			d.problem = ""
			for _, f := range files {
				a.media.add(f)
				d.attachments = append(d.attachments, f)
			}
		}
	})
}

func (a *App) sendTopic() {
	t := &a.pane.topic
	d := t.draft
	if d == nil || d.sending || a.active != t.key.Chat {
		return
	}
	text := strings.TrimSpace(d.Text)
	if text == "" && len(d.attachments) == 0 {
		return
	}
	a.loadTopic()
	if a.topicBlocked() != "" {
		return
	}
	key := t.key
	d.problem = ""
	d.dismissMention()
	mentions := selectedMentions(text, d.mentions)
	if len(mentions) > 0 {
		if _, err := im.SplitMentions(text, mentions); err != nil || !a.canMention() {
			d.problem = "提及对象不明确，请删除后重新选择"
			return
		}
	}

	if a.live == nil {
		for len(d.attachments) > 0 {
			f := d.attachments[0]
			req := d.attempt.prepare(protocol.Draft{Parent: d.Parent, Root: key.ID, InThread: true, Attachment: &f.ref})
			if err := a.echoDraft(req, nil, time.Now()); err != nil {
				d.problem = "发送失败，草稿已保留"
				return
			}
			d.attempt = sendAttempt{}
			d.attachments = d.attachments[1:]
		}
		if text != "" {
			req := d.attempt.prepare(protocol.Draft{Parent: d.Parent, Root: key.ID, InThread: true, Text: text, Mentions: mentions})
			if err := a.echoDraft(req, mentions, time.Now()); err != nil {
				d.problem = "发送失败，草稿已保留"
				return
			}
			d.attempt = sendAttempt{}
			a.finishTopic(key, d, req, a.refresh())
			return
		}
		d.Parent = key.ID
		a.finishTopic(key, d, protocol.Draft{Parent: key.ID}, a.refresh())
		return
	}

	if len(d.attachments) == 0 {
		req := protocol.Draft{Parent: d.Parent, Root: key.ID, InThread: true, SyncToChat: d.syncToChat, Text: text, Mentions: mentions}
		d.sending = true
		a.dispatch(a.live.inbox[key.Chat], &d.attempt, req, nil, func(result sendResult) {
			d.sending = false
			if result.failure != "" {
				d.problem = result.failure
				return
			}
			d.syncToChat = false
			a.finishTopic(key, d, req, result.cacheErr)
		})
		return
	}

	if _, ok := a.live.api.(mediaSender); !ok {
		d.problem = "当前连接不支持发送附件"
		return
	}
	d.pendingFiles = slices.Clone(d.attachments)
	d.attachments = nil
	d.pendingText = text
	d.pendingMentions = slices.Clone(mentions)
	d.pendingReply = d.Parent
	d.pendingSyncToChat = d.syncToChat
	d.Text = ""
	d.mentions = nil
	d.Parent = key.ID
	d.syncToChat = false
	d.sending = true
	a.sendNextTopicItem(key, d)
}

func (a *App) sendNextTopicItem(key messageRef, d *topicDraft) {
	if a.live == nil || a.live.inbox[key.Chat] == nil {
		d.sending = false
		return
	}
	restore := func(reason string) {
		d.sending = false
		d.problem = reason
		if len(d.pendingFiles) > 0 {
			d.attachments = append(slices.Clone(d.pendingFiles), d.attachments...)
		}
		if d.pendingText != "" && strings.TrimSpace(d.Text) == "" {
			d.Text = d.pendingText
			d.mentions = slices.Clone(d.pendingMentions)
		}
		if d.Parent == key.ID && d.pendingReply != "" {
			d.Parent = d.pendingReply
		}
		if d.pendingSyncToChat {
			d.syncToChat = true
		}
		d.pendingFiles, d.pendingText, d.pendingMentions, d.pendingReply, d.pendingSyncToChat = nil, "", nil, "", false
	}
	if len(d.pendingFiles) > 0 {
		file := d.pendingFiles[0]
		req := protocol.Draft{Parent: d.pendingReply, Root: key.ID, InThread: true, SyncToChat: d.pendingSyncToChat, Attachment: &file.ref}
		a.dispatch(a.live.inbox[key.Chat], &d.attempt, req, file, func(result sendResult) {
			if result.failure != "" {
				restore(result.failure)
				return
			}
			d.pendingFiles = d.pendingFiles[1:]
			a.refreshTopicAfterSend(key, d, result.cacheErr)
			if len(d.pendingFiles) > 0 || d.pendingText != "" {
				if !a.live.canSend(key.Chat) {
					restore("剩余草稿未发送")
					return
				}
				a.sendNextTopicItem(key, d)
				return
			}
			d.sending = false
			d.pendingReply = ""
			if a.pane.topic.draft != d && strings.TrimSpace(d.Text) == "" && len(d.attachments) == 0 {
				if p := a.people[key.Chat]; p != nil && p.topicDrafts[key.ID] == d {
					delete(p.topicDrafts, key.ID)
				}
			}
		})
		return
	}
	if d.pendingText != "" {
		req := protocol.Draft{Parent: d.pendingReply, Root: key.ID, InThread: true, SyncToChat: d.pendingSyncToChat, Text: d.pendingText, Mentions: d.pendingMentions}
		a.dispatch(a.live.inbox[key.Chat], &d.attempt, req, nil, func(result sendResult) {
			if result.failure != "" {
				restore(result.failure)
				return
			}
			d.pendingText, d.pendingMentions, d.pendingReply, d.pendingSyncToChat = "", nil, "", false
			d.sending = false
			a.refreshTopicAfterSend(key, d, result.cacheErr)
			if a.pane.topic.draft != d && strings.TrimSpace(d.Text) == "" && len(d.attachments) == 0 {
				if p := a.people[key.Chat]; p != nil && p.topicDrafts[key.ID] == d {
					delete(p.topicDrafts, key.ID)
				}
			}
		})
		return
	}
	d.sending = false
	d.pendingReply = ""
}

func (a *App) refreshTopicAfterSend(key messageRef, d *topicDraft, err error) {
	if a.active == key.Chat && err == nil {
		err = a.reloadTimeline(false)
	}
	if err != nil {
		d.problem = "回复已发送，请刷新查看"
	}
	if a.pane.topic.draft == d {
		a.pane.topic.cursors = nil
		a.loadTopic()
		a.pane.topic.feed.ScrollToEnd()
	}
}

func (a *App) finishTopic(key messageRef, d *topicDraft, req protocol.Draft, err error) {
	if strings.TrimSpace(d.Text) == req.Text && d.Parent == req.Parent {
		d.Text = ""
		d.mentions = nil
		d.Parent = key.ID
	}
	a.refreshTopicAfterSend(key, d, err)
	if a.pane.topic.draft != d && strings.TrimSpace(d.Text) == "" && len(d.attachments) == 0 {
		if p := a.people[key.Chat]; p != nil && p.topicDrafts[key.ID] == d {
			delete(p.topicDrafts, key.ID)
		}
	}
}
