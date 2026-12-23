package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/storage"
)

type Preferences struct {
	GroupMentionsOnly                 bool
	Alerts, Compact, Dark, Background bool
	FollowSystemTheme                 bool     `json:"FollowSystemTheme,omitempty"`
	NotifyPreview                     bool     `json:"NotifyPreview,omitempty"`
	CmdEnterToSend                    bool
	AutoRead                          bool     `json:"AutoRead,omitempty"`
	AutoReadWhitelist                 []string `json:"AutoReadWhitelist,omitempty"`
	PauseAnimations                   bool     `json:"PauseAnimations,omitempty"`
	Font                              int
}

func DefaultPreferences() Preferences {
	return Preferences{Alerts: true}
}

func clonePrefs(p Preferences) Preferences {
	p.AutoReadWhitelist = slices.Clone(p.AutoReadWhitelist)
	return p
}

func prefsEqual(a, b Preferences) bool {
	return a.GroupMentionsOnly == b.GroupMentionsOnly &&
		a.Alerts == b.Alerts &&
		a.NotifyPreview == b.NotifyPreview &&
		a.Compact == b.Compact &&
		a.Dark == b.Dark &&
		a.FollowSystemTheme == b.FollowSystemTheme &&
		a.Background == b.Background &&
		a.CmdEnterToSend == b.CmdEnterToSend &&
		a.AutoRead == b.AutoRead &&
		a.PauseAnimations == b.PauseAnimations &&
		a.Font == b.Font &&
		slices.Equal(a.AutoReadWhitelist, b.AutoReadWhitelist)
}

func (a *App) Preferences() Preferences {
	return clonePrefs(a.prefs)
}

func (a *App) ApplyPreferences(p Preferences) {
	a.prefs = clonePrefs(p)
	a.savedPrefs = clonePrefs(p)
	a.hasSavedPrefs = true
}

func (a *App) syncPreferences() {
	if a.SavePreferences == nil {
		return
	}
	if !a.hasSavedPrefs {
		a.savedPrefs = clonePrefs(a.prefs)
		a.hasSavedPrefs = true
		return
	}
	if !prefsEqual(a.prefs, a.savedPrefs) {
		a.savedPrefs = clonePrefs(a.prefs)
		a.SavePreferences(clonePrefs(a.prefs))
	}
}
type chatState struct {
	Emotions             []im.Fragment       `json:",omitempty"`
	Notices              []notice               `json:",omitempty"`
	Topics               map[string]*topicDraft `json:",omitempty"`
	Readers              map[string][]string    `json:",omitempty"`
	Started              int64                  `json:",omitempty"`
	Mentions             []im.Mention        `json:",omitempty"`
	Title                string                 `json:",omitempty"`
	Draft, Reply, Anchor string
	Pinned, Muted        bool
	PinOrder             int64 `json:",omitempty"`
	Unread               int
	Files                []string `json:",omitempty"`
}
type savedFile struct {
	File string
	Ref  im.Attachment
}
type localState struct {
	Active      string
	Contacts    map[string]chatState
	Files       []savedFile
	Stars       []messageRef
	Reactions   map[string]string
	Preferences Preferences
}

func (a *App) rememberPlace() {
	if a.active == "" || a.chat.match != "" || a.chat.jump != "" || (a.pane.name != "" && a.pane.name != "话题") {
		return
	}
	first, last := a.chat.feed.Visible()
	if first < 0 || last < first || first >= len(a.chat.rows) {
		return
	}
	p := a.people[a.active]
	p.anchor = ""
	if a.chat.newer || !a.chat.feed.AtEnd() {
		p.anchor = a.chat.rows[first].ID
	}
}

// Persistent previews have their own private directory. No browser or account
// data is stored. NewPreview remains ephemeral for tests.
func OpenLocal(db *storage.Store, now time.Time, dir string) (*App, error) {
	data, err := db.Desktop()
	if err != nil {
		return nil, err
	}
	var state localState
	if len(data) > 0 {
		if err = json.Unmarshal(data, &state); err != nil {
			return nil, err
		}
	}
	a, err := NewPreview(db, now)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	a.media.spool.dir = dir
	a.media.spool.persistent = true
	a.stickers.restore(dir)
	defer a.drafts.observe(a.people)
	if len(data) == 0 {
		return a, nil
	}
	for _, entry := range state.Files {
		if !strings.HasPrefix(entry.File, "item-") || filepath.Base(entry.File) != entry.File || entry.Ref.Key == "" {
			continue
		}
		path := filepath.Join(dir, entry.File)
		if info, e := os.Lstat(path); e == nil && info.Mode().IsRegular() && info.Size() == entry.Ref.Size {
			a.media.add(&localAsset{ref: entry.Ref, path: path})
		}
	}
	for id, st := range state.Contacts {
		p := a.people[id]
		if p == nil {
			peer, ok := colleagueByChat(id)
			if !ok || st.Started == 0 {
				continue
			}
			p = &contact{name: peer.name, members: 1}
			a.people[id] = p
		}
		p.started = st.Started
		p.readers = st.Readers
		p.topicDrafts = st.Topics
		p.mentions = st.Mentions
		p.notices = st.Notices
		p.emoji = emojiDraft{text: st.Draft, runs: st.Emotions}
		p.pinOrder = st.PinOrder
		p.title = st.Title
		p.draft, p.pinned, p.muted, p.unread, p.anchor = st.Draft, st.Pinned, st.Muted, st.Unread, st.Anchor
		if st.Reply != "" {
			if m, e := db.Get(id, st.Reply); e == nil && !m.Removed {
				p.reply = m
			}
		}
		for _, key := range st.Files {
			if f := a.media.items[key]; f != nil {
				p.attachments = append(p.attachments, f)
			}
		}
	}
	a.prefs, a.stars, a.reactions = state.Preferences, state.Stars, state.Reactions
	a.restoreEmptyChats()
	a.order()
	if p := a.people[state.Active]; p != nil {
		unread, notices := p.unread, p.notices
		if err = a.open(state.Active); err != nil {
			return nil, err
		}
		p.unread, p.notices = unread, notices
		a.chat.jump = p.anchor
	}
	return a, nil
}

// UseMediaDir gives a connected session the same persistent attachment cache
// the preview has. Call it before RestoreLocal.
func (a *App) UseMediaDir(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	a.media.spool.dir = dir
	a.media.spool.persistent = true
	a.stickers.restore(dir)
	return nil
}

// RestoreLocal reopens drafts, stars and the reading position for a connected
// account. Server chats arrive later, so per-chat state waits in pending until
// the first inbox page creates the contact.
func (a *App) RestoreLocal() error {
	data, err := a.db.Desktop()
	if err != nil {
		return err
	}
	if len(data) == 0 {
		if a.live != nil {
			a.pruneOrphanMedia()
		}
		return nil
	}
	var state localState
	if err = json.Unmarshal(data, &state); err != nil {
		return err
	}
	if !a.hasSavedPrefs {
		a.prefs = state.Preferences
	}
	a.stars, a.reactions = state.Stars, state.Reactions
	a.resume = state.Active
	if a.media.spool.dir != "" {
		a.loadSavedFiles(state.Files)
		if a.live != nil {
			a.pruneOrphanMedia()
		}
	}
	a.pending = make(map[string]chatState, len(state.Contacts))
	for id, st := range state.Contacts {
		if st.Started != 0 || st.Draft != "" || st.Title != "" || st.Reply != "" || st.Anchor != "" || len(st.Files) > 0 || len(st.Notices) > 0 || len(st.Topics) > 0 || st.Pinned || st.Muted {
			a.pending[id] = st
		}
	}
	a.drafts.observe(a.people)
	a.drafts.starsRev = a.starsRev
	return nil
}

func (a *App) loadSavedFiles(entries []savedFile) {
	for _, entry := range entries {
		if !strings.HasPrefix(entry.File, "item-") || filepath.Base(entry.File) != entry.File || entry.Ref.Key == "" {
			continue
		}
		path := filepath.Join(a.media.spool.dir, entry.File)
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() == entry.Ref.Size {
			a.media.add(&localAsset{ref: entry.Ref, path: path})
		}
	}
}

// restorePending applies state captured by RestoreLocal once a server chat
// becomes known. Unread counts stay authoritative from the server.
func (a *App) restorePending(id string) {
	st, ok := a.pending[id]
	if !ok {
		return
	}
	delete(a.pending, id)
	p := a.people[id]
	if p == nil {
		return
	}
	p.started, p.readers, p.topicDrafts, p.mentions, p.notices = st.Started, st.Readers, st.Topics, st.Mentions, st.Notices
	p.emoji = emojiDraft{text: st.Draft, runs: st.Emotions}
	p.pinOrder = st.PinOrder
	p.title = st.Title
	p.draft, p.pinned, p.muted, p.anchor = st.Draft, st.Pinned, st.Muted, st.Anchor
	if st.Reply != "" {
		if m, err := a.db.Get(id, st.Reply); err == nil && !m.Removed {
			p.reply = m
		}
	}
	for _, key := range st.Files {
		if f := a.media.items[key]; f != nil {
			p.attachments = append(p.attachments, f)
		}
	}
}

func (a *App) SaveLocal() error {
	if !a.media.spool.persistent {
		return nil
	}
	a.rememberPlace()
	active := a.active
	if a.live != nil && isThreadFeedID(active) {
		active = ""
	}
	state := localState{Active: active, Preferences: a.prefs, Stars: a.stars, Contacts: map[string]chatState{}}
	draftFileKeys := map[string]bool{}
	if a.live == nil {
		state.Reactions = a.reactions
	} else {
		// Preserve pending drafts/anchors and their attachment ownership for unpaged chats.
		for id, st := range a.pending {
			if a.people[id] == nil && !isThreadFeedID(id) {
				state.Contacts[id] = st
				for _, key := range st.Files {
					draftFileKeys[key] = true
				}
			}
		}
	}
	for id, p := range a.people {
		if a.live != nil && isThreadFeedID(id) {
			continue
		}
		p.emoji.sync(p.draft)
		var topics map[string]*topicDraft
		for root, d := range p.topicDrafts {
			if d != nil && strings.TrimSpace(d.Text) != "" {
				if topics == nil {
					topics = map[string]*topicDraft{}
				}
				topics[root] = d
			}
		}
		var files []string
		for _, f := range p.attachments {
			files = append(files, f.ref.Key)
			draftFileKeys[f.ref.Key] = true
		}
		if a.live != nil {
			if p.draft == "" && p.title == "" && p.reply.ID == "" && len(files) == 0 && len(topics) == 0 && p.anchor == "" {
				continue
			}
			state.Contacts[id] = chatState{
				Emotions: p.emoji.runs,
				Topics:   topics,
				Mentions: p.mentions,
				Title:    p.title,
				Draft:    p.draft,
				Reply:    p.reply.ID,
				Anchor:   p.anchor,
				Files:    files,
			}
			continue
		}
		st := chatState{
			Emotions: p.emoji.runs,
			Notices:  p.notices,
			Topics:   topics,
			Readers:  p.readers,
			Started:  p.started,
			Mentions: p.mentions,
			Title:    p.title,
			Draft:    p.draft,
			Reply:    p.reply.ID,
			Pinned:   p.pinned,
			PinOrder: p.pinOrder,
			Muted:    p.muted,
			Unread:   p.unread,
			Anchor:   p.anchor,
			Files:    files,
		}
		state.Contacts[id] = st
	}
	for _, f := range a.media.items {
		if f.path == "" {
			continue
		}
		if a.live != nil && !draftFileKeys[f.ref.Key] {
			continue
		}
		state.Files = append(state.Files, savedFile{filepath.Base(f.path), f.ref})
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := a.db.SaveDesktop(data); err != nil {
		return err
	}
	a.drafts.observe(a.people)
	a.drafts.starsRev = a.starsRev
	a.drafts.due, a.drafts.limit, a.drafts.retry = time.Time{}, time.Time{}, time.Time{}
	return nil
}
