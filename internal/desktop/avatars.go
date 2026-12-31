package desktop

import (
	"cmp"
	"context"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

func (t *thread) rememberPeer(m im.Message) {
	if m.Direction == "in" && m.From != t.chat.SelfID && m.From != "" && m.From != "0" && m.Type != im.SystemMessage {
		t.peerID = m.From
	}
}

func (t *thread) selfChat() bool {
	// Never infer a self chat from an outgoing message or a missing profile.
	c := t.chat
	return t.peerID == "" && c.Members <= 1 && c.Users <= 1 && (im.Chat{Type: c.Type, Users: c.Users, Members: c.Members}).IsSelf()
}

func (a *App) chatName(t *thread) string {
	if t.selfChat() && a.live != nil {
		u := a.live.account
		return cmp.Or(u.Name, a.members.people[u.ID].Name, "我")
	}
	if name := t.chat.Name; name != "" && name != t.chat.ID && (name != t.peerID || !numericID(name)) {
		return name
	}
	label := "群聊"
	if t.chat.Type == im.Direct {
		if name := a.members.people[t.peerID].Name; name != "" {
			return name
		}
		label = "单聊"
	}
	if id := t.chat.ID; len(id) > 4 && numericID(id) {
		return label + " · " + id[len(id)-4:]
	}
	return label
}

type profileSource interface {
	Profiles(context.Context, []string) (map[string]protocol.Profile, error)
}

type memberScanKey struct {
	active       string
	pane         string
	chats        int
	dbRev        uint64
	msgCount     int
	topicCount   int
	respRev      uint64
	sidebarCount int
	readersCount int
	recordID     string
	recordDepth  int
	recordLen    int
	profileVer   uint64
}

type memberCache struct {
	people            map[string]protocol.Profile
	version           uint64
	lastScan          memberScanKey
	hasLastScan       bool
	loading           bool
	refreshIncomplete bool
	nextTry           time.Time
}

// Batch the current message window and nearby conversation previews. Keep
// names and avatar URLs out of the persistent message representation.
func (a *App) loadMembers() {
	l := a.live
	source, ok := l.api.(profileSource)
	cache := &a.members
	if !ok || l.account.ID == "" || cache.loading || time.Now().Before(cache.nextTry) {
		return
	}
	scanKey := memberScanKey{
		active:       a.active,
		pane:         a.pane.name,
		chats:        len(l.inbox),
		dbRev:        a.db.Revision(),
		msgCount:     len(a.chat.messages),
		topicCount:   len(a.pane.topic.page.Messages),
		respRev:      a.chat.responses.revision,
		sidebarCount: len(a.sidebar.senders),
		readersCount: len(a.pane.details.visible()),
		recordID:     a.pane.record.msg.ID,
		recordDepth:  len(a.pane.record.stack),
		recordLen:    len(a.pane.record.msg.Record),
		profileVer:   cache.version,
	}
	if !cache.refreshIncomplete && cache.hasLastScan && cache.lastScan == scanKey {
		// Fast path: check only whether any newly visible sidebar sender is unknown.
		allKnown := true
		for _, id := range a.sidebar.senders {
			if id != "" {
				if _, known := cache.people[id]; !known {
					allKnown = false
					break
				}
			}
		}
		if allKnown {
			return
		}
	}
	cache.lastScan = scanKey
	cache.hasLastScan = true
	wanted := map[string]bool{}
	var ids []string
	add := func(id string) {
		if id == "" || wanted[id] {
			return
		}
		wanted[id] = true
		profile, known := cache.people[id]
		if !known || cache.refreshIncomplete && (profile.Name == "" || profile.AvatarURL == "") {
			ids = append(ids, id)
		}
	}
	if l.account.AvatarURL == "" || l.account.Name == "" {
		add(l.account.ID)
	}
	// Direct chats arrive without a display name. Resolve the partner from
	// the latest inbound message even before the chat is opened.
	if t := l.inbox[a.active]; t != nil && t.chat.Type == im.Direct && t.peerID == "" {
		for i := len(a.chat.messages) - 1; i >= 0 && t.peerID == ""; i-- {
			t.rememberPeer(a.chat.messages[i])
		}
	}
	for id, t := range l.inbox {
		if t.chat.Type == im.Direct {
			add(t.peerID)
			a.people[id].name = a.chatName(t)
		}
	}
	for _, id := range a.sidebar.senders {
		add(id)
	}
	for _, parent := range a.chat.parents {
		if parent.Direction == "in" && !parent.Removed && parent.Type != im.SystemMessage {
			add(parent.From)
		}
	}
	var addRecordSenders func(m im.Message, depth int)
	addRecordSenders = func(m im.Message, depth int) {
		if m.Type != im.TranscriptMessage || depth > 4 {
			return
		}
		for _, line := range m.Record {
			if line.SenderID != "" {
				add(line.SenderID)
			} else {
				raw, _ := line.Split(m.Content)
				if numericID(raw) {
					add(raw)
				}
			}
			if line.Nested != nil {
				addRecordSenders(*line.Nested, depth+1)
			}
		}
	}
	for _, rows := range [][]im.Message{a.chat.messages, a.pane.topic.page.Messages} {
		for _, m := range rows {
			if m.Direction != "out" && m.Type != im.SystemMessage {
				add(m.From)
			}
			if m.Type == im.SystemMessage && !m.Removed {
				for _, f := range m.Fragments {
					if f.MentionID != "" {
						add(f.MentionID)
					}
				}
			}
			addRecordSenders(m, 0)
		}
	}
	if a.pane.name == "聊天记录" {
		addRecordSenders(a.pane.record.msg, 0)
	}
	if a.pane.name == "阅读详情" {
		for _, id := range a.pane.details.visible() {
			add(id)
		}
	}
	for _, groups := range a.chat.responses.rows {
		for _, g := range groups {
			for _, id := range g.People {
				if id != l.account.ID && len(ids) < 80 {
					add(id)
				}
			}
		}
	}
	for _, preview := range a.chat.previews {
		for _, m := range preview {
			if m.Direction == "in" {
				add(m.From)
			}
		}
	}
	cache.refreshIncomplete = false
	if len(ids) == 0 {
		return
	}
	if len(cache.people)+len(ids) > 256 {
		for id := range cache.people {
			if !wanted[id] {
				delete(cache.people, id)
			}
		}
	}
	cache.loading = true
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		people, err := source.Profiles(ctx, ids)
		return func() {
			cache.loading = false
			if err != nil {
				l.observeAccess(err)
				cache.nextTry = time.Now().Add(time.Minute)
				return
			}
			if cache.people == nil {
				cache.people = make(map[string]protocol.Profile)
			}
			for _, id := range ids {
				// Keep the last usable fields if a refresh returned only part of a profile.
				old, fresh := cache.people[id], people[id]
				cache.people[id] = protocol.Profile{
					Name:       cmp.Or(fresh.Name, old.Name),
					AvatarURL:  cmp.Or(fresh.AvatarURL, old.AvatarURL),
					EnName:     cmp.Or(fresh.EnName, old.EnName),
					Alias:      cmp.Or(fresh.Alias, old.Alias),
					Bio:        cmp.Or(fresh.Bio, old.Bio),
					Status:     cmp.Or(fresh.Status, old.Status),
					TimeZone:   cmp.Or(fresh.TimeZone, old.TimeZone),
					Department: cmp.Or(fresh.Department, old.Department),
					Tenant:     cmp.Or(fresh.Tenant, old.Tenant),
					Email:      cmp.Or(fresh.Email, old.Email),
					City:       cmp.Or(fresh.City, old.City),
					EmployeeID: cmp.Or(fresh.EmployeeID, old.EmployeeID),
					LeaderName: cmp.Or(fresh.LeaderName, old.LeaderName),
					IsBot:      fresh.IsBot || old.IsBot,
					OrgLoaded:  fresh.OrgLoaded || old.OrgLoaded,
				}
			}
			cache.version++
			cache.hasLastScan = false
			for id, t := range l.inbox {
				if t.chat.Type == im.Direct {
					a.people[id].name = a.chatName(t)
				}
			}
		}
	})
}

func (a *App) senderName(m im.Message) string {
	return cmp.Or(a.resolvedSender(m), "群成员")
}

func (a *App) resolvedSender(m im.Message) string {
	if m.Direction == "out" {
		return "我"
	}
	name := cmp.Or(a.members.people[m.From].Name, m.SenderName, m.From)
	if a.live != nil && name == m.From && numericID(name) {
		if p := a.people[m.ChatID]; p != nil && p.members == 1 {
			return p.name
		}
		return ""
	}
	return name
}

func (a *App) selfAvatar(c *ui.Context, size float32) {
	name, raw := "我", ""
	if l := a.live; l != nil {
		p := a.members.people[l.account.ID]
		raw = cmp.Or(l.account.AvatarURL, p.AvatarURL)
		name = cmp.Or(l.account.Name, p.Name, name)
	}
	a.avatar(c, "", name, raw, size, false)
}

func (a *App) clickableSelfAvatar(c *ui.Context, anchorKey string, size float32) {
	if l := a.live; l != nil && l.account.ID != "" {
		p := a.members.people[l.account.ID]
		raw := cmp.Or(l.account.AvatarURL, p.AvatarURL)
		name := cmp.Or(l.account.Name, p.Name, "我")
		a.clickableAvatar(c, anchorKey, l.account.ID, name, raw, size)
		return
	}
	a.selfAvatar(c, size)
}

func (a *App) chatAvatar(c *ui.Context, id string, size float32, visible bool) {
	if isThreadFeedID(id) {
		a.threadFeedAvatar(c, size)
		return
	}
	p := a.people[id]
	var raw string
	key := id
	if l := a.live; l != nil {
		t := l.inbox[id]
		if t.selfChat() {
			a.selfAvatar(c, size)
			return
		}
		if p.members == 1 {
			key = cmp.Or(t.peerID, id)
		}
		if visible {
			raw = t.chat.AvatarURL
			if p.members == 1 {
				raw = cmp.Or(a.members.people[t.peerID].AvatarURL, raw)
			}
		}
	}
	a.avatar(c, key, p.name, raw, size, p.members > 1)
}

func (a *App) senderAvatar(c *ui.Context, m im.Message, size float32) {
	if a.live == nil {
		name := a.senderName(m)
		for _, who := range directory {
			if who.name == name {
				a.profileAvatar(c, who, size)
				return
			}
		}
	}
	if m.Direction == "out" {
		a.clickableSelfAvatar(c, "msg-self-"+m.ID, size)
		return
	}
	raw := a.members.people[m.From].AvatarURL
	if a.live != nil && a.people[m.ChatID].members == 1 {
		raw = cmp.Or(raw, a.live.inbox[m.ChatID].chat.AvatarURL)
	}
	a.clickableAvatar(c, "msg-"+m.ID, m.From, a.senderName(m), raw, size)
}

func (a *App) avatar(c *ui.Context, key, name, raw string, size float32, group bool) {
	radius := size / 2

	if img := a.thumbnail(raw); img != nil {
		ui.Image(c, img).Size(size, size).Fit(ui.Cover).Radius(radius).Clip().Shrink(0).Label(name + "的头像")
		return
	}
	if a.live == nil {
		if key == "studio" || key == "release" {
			groupPortrait(c, key, name, size)
			return
		}
		if icon := portraits[name]; icon != nil {
			ui.Image(c, icon).Size(size, size).Radius(radius).Clip().Shrink(0).Label(name + "的头像")
			return
		}
	} else {
		key = "live-" + key
	}
	fallbackAvatar(c, key, name, size, group)
}

func groupPortrait(c *ui.Context, key, name string, size float32) {
	names := [4]string{"林小满", "陆扬", "周闻", "许知夏"}
	color := "#cfdbf5"
	if key == "release" {
		names = [4]string{"陆扬", "我", "许知夏", "林小满"}
		color = "#c1e0dc"
	}
	gap := float32(1)
	edge := (size - gap - 4) / 2
	ui.Column(c).Size(size, size).Shrink(0).Label(name + "的头像").Background(ui.Hex(color)).Radius(size / 2).Padding(2).Gap(gap).Clip().Children(func() {
		for row := 0; row < 2; row++ {
			ui.Row(c).Gap(gap).Children(func() {
				for col := 0; col < 2; col++ {
					ui.Image(c, portraits[names[row*2+col]]).Size(edge, edge).Radius(edge * .32).Clip()
				}
			})
		}
	})
}
