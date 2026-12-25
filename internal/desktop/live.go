package desktop

import (
	"context"
	"slices"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type Service interface {
	List(context.Context, string, string) (protocol.Inbox, error)
	History(context.Context, protocol.Chat, string) (protocol.HistoryPage, error)
	Send(context.Context, protocol.Chat, string, string, string) (string, error)
}

type connection struct {
	shortcuts        shortcutState
	ctx              context.Context
	api              Service
	caps             liveCapabilities
	actions          messageActions
	updates          map[messageRef]*actionUpdate
	forwarding       bool
	retryForward     *forwardPlan
	readVersion      uint64
	account          protocol.Account
	writeBlocked     bool
	recalled         map[messageRef]bool
	inbox            map[string]*thread
	done             chan func()
	pending          int
	listing          bool
	startupRetry     inboxRetry
	next, problem    string
	startStream      func(func())
	wakeStream       chan struct{}
	pushes           chan streamEvent
	pendingNotices   map[string][]im.Message
	wake             func() bool
	refreshAfterList bool
	stopHistory      context.CancelFunc
	loading          string
	expired          func()
	generation       int
	recent           []string
	paged            bool
	streaming        bool
	online           bool
}

type fileBatch struct {
	files       []*localAsset
	caption     *protocol.Draft
	reply       im.Message
	rawDraft    string
	rawTitle    string
	rawMentions []im.Mention
	rawEmoji    emojiDraft
	wasMarkdown bool
	total       int
	sent        int
}

type thread struct {
	summary                     reactionSummary
	peerID                      string
	reading                     bool
	manualUnread                bool
	readError                   string
	readVersion                 uint64
	covered                     int32
	repairing                   bool
	gapProblem                  string
	sendingFile                 *progress
	batch                       *fileBatch
	chat                        protocol.Chat
	last                        im.Message
	next, warning               string
	loaded, sending             bool
	fileAttempt, stickerAttempt sendAttempt
	outbox                      []*textDelivery
}

func NewConnected(ctx context.Context, db *storage.Store, api Service) *App {
	a := &App{pane: &panelState{}, db: db, people: make(map[string]*contact), prefs: DefaultPreferences(), live: &connection{
		ctx: ctx, api: api, done: make(chan func(), 8), inbox: make(map[string]*thread),
	}}
	a.live.wake = a.wakeLive
	a.live.expired = func() {
		if a.AuthExpired != nil {
			a.AuthExpired()
		}
	}
	a.live.caps = bindCapabilities(api)
	a.live.actions = a.live.caps.actions
	a.live.updates = make(map[messageRef]*actionUpdate)
	a.list("")
	return a
}

// SetWake registers a host main-thread scheduler so background jobs and
// incoming push events are processed even while the window is occluded or hidden.
func (a *App) SetWake(fn func(func())) {
	a.wakeMu.Lock()
	a.wakeFn = fn
	a.wakeMu.Unlock()
	if fn != nil {
		a.media.wake = a.wakeMedia
		if a.live != nil {
			fn(a.drainLive)
		}
	} else {
		a.media.wake = nil
	}
}

func (a *App) hasWake() bool {
	a.wakeMu.Lock()
	ok := a.wakeFn != nil
	a.wakeMu.Unlock()
	return ok
}

func (a *App) wakeLive() bool {
	a.wakeMu.Lock()
	fn := a.wakeFn
	a.wakeMu.Unlock()
	if fn == nil {
		return false
	}
	fn(a.drainLive)
	return true
}

// Jobs capture immutable request values. Only the UI thread applies results.
func (l *connection) job(work func() func()) {
	l.pending++
	go func() {
		apply := work()
		select {
		case l.done <- apply:
			if l.wake != nil {
				l.wake()
			}
		case <-l.ctx.Done():
		}
	}()
}

func (a *App) drainLive() {
	if a.live == nil {
		return
	}
	a.drainJobs()
	if a.live.startStream != nil && a.live.account.ID != "" && a.hasWake() {
		a.live.startStream(nil)
		a.live.startStream = nil
	}
	a.drainPushes()
	a.badge()
}

func (a *App) drainJobs() {
	l := a.live
	for len(l.done) > 0 {
		apply := <-l.done
		l.pending--
		apply()
	}
}

func (a *App) drainPushes() {
	l := a.live
	for count := len(l.pushes); count > 0; count-- {
		event := <-l.pushes
		if event.problem != "" {
			l.online = false
			l.observeAccess(event.cause)
			l.problem = event.problem
			continue
		}
		if event.readers.ID != "" {
			if event.readers.Chat == a.active {
				a.chat.receipts.markStale(event.readers.ID)
			}
			continue
		}
		if len(event.reactions) > 0 {
			for _, id := range event.reactions {
				a.chat.responses.invalidate(id)
				for _, t := range l.inbox {
					if t.summary.id == id {
						t.summary = reactionSummary{}
					}
				}
			}
			continue
		}
		if event.restored {
			l.online = true
			if !event.initial {
				a.chat.responses.reload()
				a.chat.receipts.reload()
				a.refreshInbox()
			}
			continue
		}
		if err := a.applyPush(event.rows); err != nil {
			a.problem = "接收新消息失败"
		}
	}
}

func (a *App) tick(c *ui.Context) {
	l := a.live
	a.drainJobs()
	if r := &l.startupRetry; r.delay > 0 && !l.listing {
		if r.due.IsZero() {
			r.due = c.Now().Add(r.delay)
		}
		switch {
		case l.ctx.Err() != nil || l.writeBlocked || l.account.ID != "":
			*r = inboxRetry{}
		case c.Now().Before(r.due):
			c.After(min(time.Second, r.due.Sub(c.Now())))
		default:
			a.list("")
		}
	}
	if l.startStream != nil && l.account.ID != "" {
		svc := c.Services()
		l.startStream(svc.Invalidate)
		l.startStream = nil
	}
	a.drainPushes()
}

func (a *App) schedule(c *ui.Context) {
	l := a.live
	if l.pending > 0 {
		c.After(80 * time.Millisecond)
	}
}

func (a *App) fetch(token string) {
	l := a.live
	id := a.active
	if id == "" || l.loading == id {
		return
	}
	if l.stopHistory != nil {
		l.stopHistory()
	}
	ctx, cancel := context.WithCancel(l.ctx)
	l.stopHistory = cancel
	l.loading = id
	l.generation++
	if err := a.retainChat(id); err != nil {
		cancel()
		l.loading = ""
		a.problem = "无法更新会话缓存，请重试"
		return
	}
	seq := l.generation
	t := l.inbox[id]
	chat := t.chat
	l.job(func() func() {
		defer cancel()
		page, err := l.api.History(ctx, chat, token)
		return func() {
			if seq != l.generation {
				return
			}
			l.loading = ""
			if err != nil {
				a.problem = "消息同步失败，请点击右上角刷新"
				if l.observeAccess(err) {
					a.problem = err.Error()
				}
				return
			}
			first := !t.loaded
			covered := chat.Position
			if first && token == "" {
				switch {
				case chat.Position > 0:
					from := max(int32(0), chat.Position-50)
					if chat.Position < 50 && slices.ContainsFunc(page.Messages, func(m im.Message) bool { return m.Position == 0 }) {
						from = -1
					}
					covered, err = historyCoverage(id, page.Messages, from, chat.Position)
					if err != nil {
						a.problem = "消息位置冲突，请刷新会话"
						return
					}
				case chat.HasMessages:
					covered, err = historyCoverage(id, page.Messages, -1, 0)
					if err != nil {
						a.problem = "消息位置冲突，请刷新会话"
						return
					}
				}
			}
			if err = a.syncPage(t, page, token); err != nil {
				a.problem = "消息缓存更新失败，请重试"
				return
			}
			a.topicSummaries(chat, page.Messages)
			if token == "" {
				a.chat.responses.reload()
				a.chat.receipts.reload()
			}
			if token == "" {
				a.afterInboxLoad(id)
			}
			if first {
				t.covered = covered
			}
			a.repair(t)
		}
	})
}

func (a *App) syncPage(t *thread, page protocol.HistoryPage, token string) error {
	n, err := a.syncHistory(page.Messages)
	if err != nil {
		return err
	}
	if !t.loaded || token != "" || (t.next == "" && !a.chat.older && len(a.chat.messages) < 50 && page.Next != "") {
		t.next = page.Next
	}
	t.loaded = true
	if len(page.Messages) > 0 {
		t.chat.HasMessages = true
	}
	a.problem = ""
	if token == "" && len(page.Messages) > 0 {
		latest, e := a.db.Page(storage.Timeline{ChatID: t.chat.ID, ExcludeTopicOnly: true}, nil, 1)
		if e != nil {
			return e
		}
		if len(latest.Messages) > 0 {
			a.previewLast(t, latest.Messages[0])
		}
	}
	if n == 0 || a.active != t.chat.ID {
		return nil
	}
	return a.reloadTimeline(token != "")
}

func (a *App) reloadTimeline(older bool) error {
	// Keep the visible anchor while reading older messages or search results.
	center := ""
	if len(a.chat.rows) > 0 && (older || a.chat.newer || !a.chat.feed.AtEnd()) {
		first, _ := a.chat.feed.Visible()
		center = a.chat.rows[max(0, min(first, len(a.chat.rows)-1))].ID
	}
	if err := a.load(a.active, a.chat.match, center); err != nil {
		return err
	}
	if center != "" {
		a.chat.feed.HoldPlace()
	} else {
		a.chat.feed.ScrollToEnd()
	}
	return nil
}

func (a *App) previewLast(t *thread, m im.Message) {
	m = sidebarMessage(m)
	t.last = m
	t.rememberPeer(m)
	for i := range a.chats {
		if a.chats[i].ID == t.chat.ID {
			a.chats[i].Last = m
			break
		}
	}
}
