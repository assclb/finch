package desktop

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type readerSource interface {
	ReaderStates(context.Context, protocol.Chat, []string, bool) (map[string]protocol.ReaderState, error)
}

type mentionReaderSource interface {
	MentionReadStates(context.Context, protocol.Chat, []protocol.MentionTarget) (map[string]protocol.ReaderState, error)
}

type receiptCount struct {
	read, unread   int
	checked        time.Time
	known, retried bool
	stale          bool
	staleGen       uint64
	mentionRead    map[string]bool
}

type receiptWindow struct {
	rows     map[string]*receiptCount
	loading  *bool
	revision uint64
}

// invalidate drops the cached entry so an explicit user refresh shows loading
// feedback and surfaces errors in the reader details panel.
func (w *receiptWindow) invalidate(id string) {
	w.revision++
	delete(w.rows, id)
}

// markStale schedules a silent background refresh for one message while keeping
// its last known ring and @mention read indicators visible without flashing.
func (w *receiptWindow) markStale(id string) {
	w.revision++
	if v := w.rows[id]; v != nil {
		v.stale = true
		v.staleGen = w.revision
	}
}

// reload schedules silent background refreshes for entries that are not already
// fully read, preserving current rings across WebSocket reconnects and refreshes.
func (w *receiptWindow) reload() {
	w.revision++
	for _, v := range w.rows {
		if v == nil || (v.known && v.unread == 0) {
			continue
		}
		v.stale = true
		v.staleGen = w.revision
	}
}

type readerDetails struct {
	count  *receiptCount
	state  protocol.ReaderState
	unread bool
	page   int
}

func (a *App) canShowReaders(m im.Message) bool {
	l := a.live
	if l == nil || a.active != m.ChatID || m.Direction != "out" || m.Removed || m.Type == im.SystemMessage || m.ID == "" || l.recalled[ref(m)] || m.From != "" && m.From != l.account.ID {
		return false
	}
	t := l.inbox[m.ChatID]
	_, ok := l.api.(readerSource)
	return ok && t != nil && !t.selfChat()
}

// Counts are scoped to the current chat. A notification removes the entry,
// so a late lookup cannot overwrite a newer read event. Member IDs only live
// in the open panel. Fetch at most one batch at a time.
func (a *App) syncReaders(c *ui.Context) {
	l, w := a.live, &a.chat.receipts
	if l == nil || a.hidden || l.loading == a.active || w.loading != nil {
		return
	}
	src, ok := l.api.(readerSource)
	if !ok || l.inbox[a.active] == nil {
		return
	}
	panel := a.pane
	var ids []string
	now := c.Now()
	due := func(id string) bool {
		v := w.rows[id]
		if v == nil || v.stale {
			return true
		}
		if v.known && v.unread == 0 {
			return false
		}
		// A bounded fallback for missing push notices, only while visible.
		interval := time.Minute
		if !v.known && !v.retried {
			interval = 5 * time.Second
		}
		if wait := v.checked.Add(interval).Sub(now); wait > 0 {
			c.After(wait)
			return false
		}
		return true
	}
	if panel.name == "阅读详情" && a.canShowReaders(panel.receipt) {
		id := panel.receipt.ID
		if due(id) || panel.details.count != w.rows[id] {
			ids = []string{id}
		}
	}
	users := len(ids) > 0
	mentionTargets := map[string][]string{}
	if !users {
		seen := map[string]bool{}
		collect := func(m im.Message) {
			if len(ids) >= 50 || seen[m.ID] || !a.canShowReaders(m) || !due(m.ID) {
				return
			}
			seen[m.ID] = true
			ids = append(ids, m.ID)
			if uids := a.mentionedUserIDs(m); len(uids) > 0 {
				mentionTargets[m.ID] = uids
			}
		}
		if panel.name == "话题" && len(panel.topic.page.Messages) > 0 {
			rows := panel.topic.page.Messages
			first, last := panel.topic.feed.Visible()
			if last < first {
				first, last = max(0, len(rows)-20), len(rows)-1
			}
			for i := min(last, len(rows)-1); i >= max(0, first) && len(ids) < 50; i-- {
				collect(rows[i])
			}
		}
		first, last := a.chat.feed.Visible()
		for i := min(last, len(a.chat.rows)-1); i >= max(0, first) && len(ids) < 50; i-- {
			collect(a.chat.rows[i])
		}
	}
	if len(ids) == 0 {
		return
	}
	if w.rows == nil {
		w.rows = make(map[string]*receiptCount)
	}
	if len(w.rows) > 256 {
		keep := map[string]bool{panel.receipt.ID: true}
		for _, m := range a.chat.rows {
			keep[m.ID] = true
		}
		for _, m := range panel.topic.page.Messages {
			keep[m.ID] = true
		}
		for id := range w.rows {
			if !keep[id] {
				delete(w.rows, id)
			}
		}
	}
	chat := l.inbox[a.active].chat
	mentionSrc, hasMentionSrc := l.api.(mentionReaderSource)
	w.loading = &users
	fetchRev := w.revision
	for _, id := range ids {
		if w.rows[id] == nil {
			w.rows[id] = &receiptCount{}
		}
	}
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		states, err := src.ReaderStates(ctx, chat, ids, users)
		var mentionStates map[string]protocol.ReaderState
		if err == nil && !users && hasMentionSrc && len(mentionTargets) > 0 {
			var batch []protocol.MentionTarget
			for _, id := range ids {
				uids := mentionTargets[id]
				if len(uids) == 0 {
					continue
				}
				if s, ok := states[id]; ok && s.Read > 0 && s.Unread > 0 {
					batch = append(batch, protocol.MentionTarget{MessageID: id, UserIDs: uids})
					if len(batch) >= 30 {
						break
					}
				}
			}
			if len(batch) > 0 {
				mentionStates, _ = mentionSrc.MentionReadStates(ctx, chat, batch)
			}
		}
		return func() {
			if w.loading != &users || a.active != chat.ID {
				return
			}
			w.loading = nil
			for _, id := range ids {
				prev := w.rows[id]
				if prev == nil || l.recalled[messageRef{chat.ID, id}] {
					continue
				}
				stillStale := prev.staleGen > fetchRev
				s, found := states[id]
				if !users && (err != nil || !found) && prev.known {
					// Preserve the last known ring instead of regressing to loading dots.
					w.rows[id] = &receiptCount{
						read:        prev.read,
						unread:      prev.unread,
						checked:     now,
						known:       true,
						retried:     true,
						stale:       stillStale,
						staleGen:    prev.staleGen,
						mentionRead: prev.mentionRead,
					}
					continue
				}
				var mRead map[string]bool
				if ms, ok := mentionStates[id]; ok {
					mRead = make(map[string]bool, len(ms.Readers)+len(ms.Unreaders))
					for _, u := range ms.Readers {
						mRead[u] = true
					}
					for _, u := range ms.Unreaders {
						if _, exists := mRead[u]; !exists {
							mRead[u] = false
						}
					}
				} else if users && (len(s.Readers) > 0 || len(s.Unreaders) > 0) {
					mRead = make(map[string]bool, len(s.Readers)+len(s.Unreaders))
					for _, u := range s.Readers {
						mRead[u] = true
					}
					for _, u := range s.Unreaders {
						if _, exists := mRead[u]; !exists {
							mRead[u] = false
						}
					}
				} else if found && err == nil && prev.mentionRead != nil && s.Read == prev.read && s.Unread == prev.unread {
					mRead = prev.mentionRead
				}
				count := &receiptCount{
					read:        s.Read,
					unread:      s.Unread,
					checked:     now,
					known:       found && err == nil,
					retried:     !prev.checked.IsZero(),
					stale:       stillStale,
					staleGen:    prev.staleGen,
					mentionRead: mRead,
				}
				w.rows[id] = count
				if users && a.pane == panel {
					panel.details.count = count
					panel.details.state = s
				}
			}
		}
	})
}

func (a *App) mentionReadState(m im.Message, userID string) (known bool, read bool) {
	if a.live == nil || m.Direction != "out" || userID == "" || userID == "all" || userID == a.live.account.ID {
		return false, false
	}
	v := a.chat.receipts.rows[m.ID]
	if v == nil || !v.known {
		return false, false
	}
	if v.unread == 0 {
		return true, true
	}
	if v.read == 0 {
		return true, false
	}
	if v.mentionRead != nil {
		if r, ok := v.mentionRead[userID]; ok {
			return true, r
		}
	}
	return false, false
}

func (a *App) mentionedUserIDs(m im.Message) []string {
	selfID := ""
	if a.live != nil {
		selfID = a.live.account.ID
	}
	seen := map[string]bool{}
	var out []string
	add := func(uid string) {
		if uid == "" || uid == "all" || uid == selfID || seen[uid] {
			return
		}
		seen[uid] = true
		out = append(out, uid)
	}
	for _, f := range m.Fragments {
		if f.MentionID != "" {
			add(f.MentionID)
		}
	}
	if len(out) == 0 {
		for _, f := range a.inferredMentionFragments(m) {
			add(f.MentionID)
		}
	}
	return out
}

type mentionNameIndex struct {
	chatID     string
	msgCount   int
	rosterLen  int
	membersVer uint64
	unique     []colleague
}

func hasCandidateAt(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] != '@' {
			continue
		}
		if i == 0 {
			return true
		}
		prev := text[i-1]
		if !((prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_') {
			return true
		}
	}
	return false
}

func (a *App) cachedUniqueMentions(chatID string) []colleague {
	rosterLen := 0
	if r := a.roster.chats[chatID]; r != nil {
		rosterLen = len(r.members)
	}
	idx := &a.chat.mentionIdx
	if idx.chatID == chatID && idx.msgCount == len(a.chat.messages) && idx.rosterLen == rosterLen && idx.membersVer == a.members.version {
		return idx.unique
	}
	members := a.groupMembers()
	counts := make(map[string]int, len(members))
	for _, w := range members {
		if w.name != "" && validMentionID(w.id) && w.id != "all" {
			counts[w.name]++
		}
	}
	unique := make([]colleague, 0, len(members))
	for _, w := range members {
		if w.name != "" && counts[w.name] == 1 {
			unique = append(unique, w)
		}
	}
	slices.SortFunc(unique, func(x, y colleague) int { return len(y.name) - len(x.name) })
	*idx = mentionNameIndex{
		chatID:     chatID,
		msgCount:   len(a.chat.messages),
		rosterLen:  rosterLen,
		membersVer: a.members.version,
		unique:     unique,
	}
	return unique
}

// inferredMentionFragments provides a safe fallback for older cached outgoing
// group messages saved before MentionID fragments were recorded.
func (a *App) inferredMentionFragments(m im.Message) []im.Fragment {
	if a.live == nil || !hasCandidateAt(m.Content) {
		return nil
	}
	p := a.people[m.ChatID]
	if p == nil || p.members <= 1 {
		return nil
	}
	for _, f := range m.Fragments {
		if f.MentionID != "" {
			return nil
		}
	}
	a.ensureChatRoster(m.ChatID)
	unique := a.cachedUniqueMentions(m.ChatID)
	if len(unique) == 0 {
		return nil
	}

	var out []im.Fragment
	text := m.Content
	for i := 0; i < len(text); {
		if text[i] != '@' {
			_, sz := utf8.DecodeRuneInString(text[i:])
			i += max(sz, 1)
			continue
		}
		if i > 0 {
			prev := text[i-1]
			if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' {
				i++
				continue
			}
		}
		matched := false
		rest := text[i+1:]
		for _, w := range unique {
			if strings.HasPrefix(rest, w.name) {
				end := i + 1 + len(w.name)
				out = append(out, im.Fragment{Start: i, End: end, MentionID: w.id})
				i = end
				matched = true
				break
			}
		}
		if !matched {
			i++
		}
	}
	return out
}
