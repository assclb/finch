package desktop

import (
	"slices"
	"strings"
	"sync"
	"time"

	"finch/internal/im/storage"
	"finch/internal/trigger"
)

// HostHooks defines native macOS platform callbacks injected by cmd/finch.
// Keeping them embedded in App preserves direct field access while clearly
// separating host integration boundaries from chat UI state.
type HostHooks struct {
	Notify                                    func(title, body string, open func())
	SetBadge                                  func(int)
	WindowFocused                             func() bool
	SystemDark                                func() bool
	SavePreferences                           func(Preferences)
	PickFiles                                 func(images bool) ([]string, error)
	SaveFile                                  func(name string) (string, error)
	OpenLogin                                 func()
	Logout                                    func()
	WindowShortcut, ShotShortcut, OCRShortcut *WindowShortcut
	Capture                                   func(hide, ocr bool, insert func([]byte) bool)
	RecognizeImage                            func([]byte)
	PinImage                                  func([]byte)
	// AuthExpired is called once when the server rejects the account. The host
	// can show a notification and open the login window.
	AuthExpired       func()
	ReportInbox       func(InboxReport) error
	OnIncomingMessage func(IncomingEvent)
	OnBotGateChanged  func(bool)
	LoadTriggers      func() trigger.Config
	SaveTriggers      func(trigger.Config) error
	TriggerLogs       func(limit int) []trigger.LogEntry
}

type App struct {
	HostHooks

	// Storage, live transport, and host main-thread wake hook.
	db     *storage.Store
	live   *connection
	wakeMu sync.Mutex
	wakeFn func(func())

	// Conversation model, preferences, and transient session state.
	people          map[string]*contact
	pending         map[string]chatState
	resume          string
	chats           []storage.ChatSummary
	active, problem string
	prefs           Preferences
	savedPrefs      Preferences
	hasSavedPrefs   bool
	stars           []messageRef
	starsRev        uint64
	reactions       map[string]string
	recalled        map[messageRef]recalledDraft
	hidden          bool
	lastBadge       int
	deferred        []func()
	botReplyGate    bool
	emittedMsgs     []string

	// Window panes, views, and bounded in-memory caches.
	chat        chatWindow
	pane        *panelState
	selection   messageSelection
	input       composerState
	sidebar     sidebarState
	display     viewer
	preview     int
	media       mediaSession
	stickers    stickerLibrary
	drafts      draftSaver
	icons       thumbnails
	members     memberCache
	roster      chatRosterCache
	cardAction  cardActionState
	profileCard profileCardState
	voice       voicePlayer
	customEmoji customEmojiCache
}

func (a *App) refresh() error {
	chats, err := a.db.Chats(100)
	if err != nil {
		return err
	}
	a.chats = chats
	for i, row := range chats {
		// Keep offline text searchable without retaining rich message payloads.
		last := &a.chats[i].Last
		last.Record, last.Buttons, last.Attachment = nil, nil, nil
		last.Fragments = sidebarMessage(*last).Fragments
		if a.people[row.ID] == nil {
			a.people[row.ID] = &contact{name: row.Name, members: 1}
		}
	}
	a.restoreEmptyChats()
	a.order()
	return nil
}

func (a *App) order() {
	if a.live != nil {
		return
	}
	slices.SortStableFunc(a.chats, func(x, y storage.ChatSummary) int {
		return int(a.chatTime(y) - a.chatTime(x))
	})
}

func (a *App) open(id string) error {
	if err := a.load(id, "", ""); err != nil {
		return err
	}
	if a.active != id {
		a.cardAction = cardActionState{}
		a.profileCard = profileCardState{}
		a.chat.receipts = receiptWindow{}
		a.chat.responses = reactionWindow{revision: a.chat.responses.revision + 1}
		a.media.auto.cancel()
		a.media.auto.failed = nil
		a.media.motion.stopAll()
	}
	a.active = id
	a.selectPanel("")
	a.selection.clear()
	a.chat.resetView()
	a.input = composerState{}
	if a.live == nil {
		a.people[id].setUnread(0)
	}
	a.preview = 0
	a.problem = ""
	return nil
}

func contains(text, query string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSpace(query)))
}

const (
	allFilter = iota
	unreadFilter
	groupFilter
	pinnedFilter
	directFilter
	draftFilter
	mentionFilter
)

func (a *App) hasUnreadMention() bool {
	for _, chat := range a.chats {
		if isThreadFeedID(chat.ID) {
			continue
		}
		if p := a.people[chat.ID]; p != nil && p.latestMention() != "" {
			return true
		}
	}
	return false
}

func (a *App) hasUnreadChat() bool {
	for _, chat := range a.chats {
		if p := a.people[chat.ID]; p != nil && (p.unread > 0 || p.latestMention() != "") {
			return true
		}
	}
	return false
}

// jumpNextUnread cycles to the next unread conversation, prioritizing @me mentions,
// then unmuted unread chats, then muted unread chats.
func (a *App) jumpNextUnread() bool {
	n := len(a.chats)
	if n == 0 {
		return false
	}
	start := 0
	for i, chat := range a.chats {
		if chat.ID == a.active {
			start = (i + 1) % n
			break
		}
	}
	pick := func(match func(id string, p *contact) bool) string {
		var fallback string
		for off := 0; off < n; off++ {
			chat := a.chats[(start+off)%n]
			p := a.people[chat.ID]
			if p == nil || !match(chat.ID, p) {
				continue
			}
			if chat.ID == a.active {
				fallback = chat.ID
				continue
			}
			return chat.ID
		}
		return fallback
	}
	if id := pick(func(id string, p *contact) bool { return !isThreadFeedID(id) && p.latestMention() != "" }); id != "" {
		if msg := a.people[id].latestMention(); msg != "" {
			a.openNotice(messageRef{id, msg})
			return true
		}
	}
	if id := pick(func(_ string, p *contact) bool { return p.unread > 0 && !p.muted }); id != "" {
		a.choose(id)
		return true
	}
	if id := pick(func(_ string, p *contact) bool { return p.unread > 0 }); id != "" {
		a.choose(id)
		return true
	}
	return false
}

func (a *App) visible() []storage.ChatSummary {
	result := make([]storage.ChatSummary, 0, len(a.chats))
	for _, chat := range a.chats {
		p := a.people[chat.ID]
		isThread := isThreadFeedID(chat.ID)
		if (a.sidebar.filter == unreadFilter && p.unread == 0) ||
			(a.sidebar.filter == mentionFilter && (isThread || p.latestMention() == "")) ||
			(a.sidebar.filter == directFilter && (isThread || p.members != 1)) ||
			(a.sidebar.filter == groupFilter && (isThread || p.members == 1)) ||
			(a.sidebar.filter == pinnedFilter && (isThread || !a.pinned(chat.ID))) {
			continue
		}
		if a.sidebar.query == "" || contains(p.name+" "+chat.Last.Content+" "+p.draft, a.sidebar.query) {
			result = append(result, chat)
		}
	}
	return result
}

func (a *App) choose(id string) {
	if isThreadFeedID(id) {
		a.openThreadFeed(id)
		return
	}
	a.rememberPlace()
	p := a.people[id]
	if p == nil {
		return
	}
	unread := p.unread
	if err := a.open(id); err != nil {
		a.problem = "读取失败，请重新选择会话"
		return
	}
	if unread > 0 && len(a.chat.messages) > 0 {
		a.chat.firstUnread = a.chat.messages[max(0, len(a.chat.messages)-unread)].ID
		if unread > len(a.chat.messages) {
			if k, err := a.db.UnreadAnchor(id, unread); err == nil {
				a.chat.firstUnread = k
			}
		}
		if a.live == nil {
			a.readLocal(id, unread)
		}
	}
	if p.anchor != "" {
		a.chat.jump = p.anchor
	}
	if a.live != nil {
		if t := a.live.inbox[id]; t != nil {
			t.manualUnread = false
		}
		a.fetch("")
	}
}

func dayLabel(t, now time.Time, today, other string) string {
	switch t.Format("20060102") {
	case now.Format("20060102"):
		return today
	case now.AddDate(0, 0, -1).Format("20060102"):
		return "昨天"
	}
	return t.Format(other)
}

func (a *App) stamp(ts int64) string {
	t := time.Unix(ts, 0)
	return dayLabel(t, time.Now(), t.Format("15:04"), "01/02")
}
