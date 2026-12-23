package desktop

import (
	"slices"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

// Observe the completed frame. A paste can finish in a different chat, and
// the composer, context menu and topic panel can all change drafts.
type draftSaver struct {
	seen              map[string]*draftSnapshot
	starsRev          uint64
	due, limit, retry time.Time
}

type topicSnapshot struct{ text, parent string }

type draftSnapshot struct {
	emotions           []im.Fragment
	title, text, reply string
	files              []string
	mentions           []im.Mention
	topics             map[string]topicSnapshot
}

// Keep string headers and IDs only. Never retain attachments or message bodies
// through a reply, and do not serialize the desktop on unchanged frames.
func (s *draftSnapshot) observe(p *contact) (changed, flush bool) {
	changed = s.text != p.draft || s.title != p.title || s.reply != p.reply.ID
	flush = s.text != "" && p.draft == "" || s.title != "" && p.title == "" || s.reply != "" && p.reply.ID == "" || len(s.files) > len(p.attachments)
	s.text, s.title, s.reply = p.draft, p.title, p.reply.ID
	p.emoji.sync(p.draft)
	if !slices.Equal(s.emotions, p.emoji.runs) {
		changed = true
		s.emotions = slices.Clone(p.emoji.runs)
	}
	if !slices.Equal(s.mentions, p.mentions) {
		changed = true
		s.mentions = slices.Clone(p.mentions)
	}
	if !slices.EqualFunc(s.files, p.attachments, func(k string, f *localAsset) bool { return k == f.ref.Key }) {
		changed = true
		s.files = nil
		for _, f := range p.attachments {
			s.files = append(s.files, f.ref.Key)
		}
	}
	for root := range s.topics {
		if d := p.topicDrafts[root]; d == nil || d.Text == "" {
			delete(s.topics, root)
			changed, flush = true, true
		}
	}
	for root, d := range p.topicDrafts {
		if d == nil || d.Text == "" {
			continue
		}
		next := topicSnapshot{d.Text, d.Parent}
		if s.topics[root] != next {
			if s.topics == nil {
				s.topics = make(map[string]topicSnapshot)
			}
			s.topics[root] = next
			changed = true
		}
	}
	return
}

func (s *draftSaver) observe(people map[string]*contact) (changed, flush bool) {
	if s.seen == nil {
		s.seen = make(map[string]*draftSnapshot)
	}
	for id, p := range people {
		prev := s.seen[id]
		if prev == nil {
			prev = &draftSnapshot{}
			s.seen[id] = prev
		}
		dirty, removed := prev.observe(p)
		changed, flush = changed || dirty, flush || removed
	}
	return
}

func (a *App) scheduleDraftSave(c *ui.Context) {
	wasHealthy := a.drafts.retry.IsZero()
	if wait := a.autosave(c.Now()); wait > 0 {
		c.After(wait)
	}
	if wasHealthy != a.drafts.retry.IsZero() {
		c.Invalidate()
	}
}

// Debounce typing, cap continuous edits, and persist removals immediately so
// a recently sent draft does not reappear on the next launch.
func (a *App) autosave(now time.Time) time.Duration {
	if !a.media.spool.persistent {
		return 0
	}
	s := &a.drafts
	changed, flush := s.observe(a.people)
	if s.starsRev != a.starsRev {
		s.starsRev = a.starsRev
		changed, flush = true, true
	}
	if changed {
		if s.limit.IsZero() {
			s.limit = now.Add(5 * time.Second)
		}
		s.due = now.Add(750 * time.Millisecond)
		if s.due.After(s.limit) {
			s.due = s.limit
		}
		if flush {
			s.due = now
		}
	}
	if s.due.IsZero() {
		return 0
	}
	if !s.retry.IsZero() {
		s.due = s.retry
	}
	if now.Before(s.due) {
		return s.due.Sub(now)
	}
	if err := a.SaveLocal(); err != nil {
		s.retry = now.Add(5 * time.Second)
		return s.retry.Sub(now)
	}
	return 0
}
