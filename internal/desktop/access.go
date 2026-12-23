package desktop

import (
	"errors"

	"finch/internal/im/protocol"
)

// Only an explicit permission or account error disables writes for the
// current connection. Refreshing the inbox reuses the same client identity.
func (l *connection) observeAccess(err error) bool {
	if !errors.Is(err, protocol.ErrAccount) && !errors.Is(err, protocol.ErrReadOnly) {
		return false
	}
	first := !l.writeBlocked
	l.writeBlocked = true
	if first && l.expired != nil {
		l.expired()
	}
	return true
}

func (l *connection) canSend(id string) bool {
	t := l.inbox[id]
	return !l.writeBlocked && l.account.CanSend && l.account.ID != "" && t != nil && t.chat.ThreadFeed == nil && t.chat.SelfID == l.account.ID
}

func (a *App) writable(id string) bool {
	if a.live == nil {
		return a.people[id] != nil
	}
	return a.live.actions != nil && a.live.canSend(id)
}
