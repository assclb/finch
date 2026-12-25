package desktop

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"golang.org/x/net/websocket"
)

type streamEvent struct {
	reactions []string
	readers   messageRef
	rows      []im.Message
	problem   string
	cause     error
	restored  bool
	initial   bool
}

// The caller supplies a new authorized stream for the same account each time.
// No credentials, URLs or application login state are retained by the UI.
type OpenStream func(context.Context) (*websocket.Conn, error)

func NewReconnectingSession(ctx context.Context, db *storage.Store, client StreamService, open OpenStream) *App {
	a := NewConnected(ctx, db, client)
	a.bindStream(ctx, client, nil, open)
	return a
}

func (a *App) bindStream(ctx context.Context, client StreamService, first *websocket.Conn, open OpenStream) {
	q := make(chan streamEvent, 8)
	wake := make(chan struct{}, 1)
	a.live.pushes = q
	a.live.wakeStream = wake
	a.live.streaming = true
	a.live.startStream = func(invalidate func()) {
		go readStreamWithWake(ctx, client, first, open, wake, func(event streamEvent) error {
			select {
			case q <- event:
				if !a.wakeLive() && invalidate != nil {
					invalidate()
				}
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}
}

func (l *connection) nudgeStream() {
	if l == nil || l.wakeStream == nil {
		return
	}
	select {
	case l.wakeStream <- struct{}{}:
	default:
	}
}

// WakeSync reconciles the inbox and interrupts any pending reconnect backoff
// when the user wakes the Mac or brings the window back into focus.
func (a *App) WakeSync() {
	if a.live == nil {
		return
	}
	if !a.live.online {
		a.live.nudgeStream()
	}
	a.refreshInbox()
}

func readStream(ctx context.Context, client StreamService, ws *websocket.Conn, open OpenStream, emit func(streamEvent) error) {
	readStreamWithWake(ctx, client, ws, open, nil, emit)
}

func readStreamWithWake(ctx context.Context, client StreamService, ws *websocket.Conn, open OpenStream, wake <-chan struct{}, emit func(streamEvent) error) {
	var delay time.Duration
	connectedOnce := false
	for ctx.Err() == nil {
		var err error
		if ws == nil && open != nil {
			ws, err = open(ctx)
		}
		if ws != nil && err == nil {
			initial := !connectedOnce
			connectedOnce = true
			if open != nil && emit(streamEvent{restored: true, initial: initial}) != nil {
				ws.Close()
				return
			}
			started := time.Now()
			deliver := func(rows []im.Message) error {
				delay = 0
				return emit(streamEvent{rows: rows})
			}
			if stream, ok := client.(interface {
				ReadPushUpdates(context.Context, *websocket.Conn, func([]im.Message) error, func([]string) error, func(string, string) error) error
			}); ok {
				err = stream.ReadPushUpdates(ctx, ws, deliver, func(ids []string) error { return emit(streamEvent{reactions: ids}) },
					func(chat, id string) error { return emit(streamEvent{readers: messageRef{chat, id}}) })
			} else {
				err = client.ReadPush(ctx, ws, deliver)
			}
			if time.Since(started) > time.Minute {
				delay = 0
			}
		}
		ws = nil
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, protocol.ErrAccount) {
			emit(streamEvent{problem: protocol.ErrAccount.Error(), cause: err})
			return
		}
		if open == nil {
			emit(streamEvent{problem: "推送已断开，请重新连接"})
			return
		}
		delay = min(30*time.Second, max(time.Second, 2*delay))
		if emit(streamEvent{problem: "推送已断开，正在重连…"}) != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
			delay = 0
		case <-time.After(delay):
		}
	}
}

// A message ID is a unique SQLite key. Counting two positions for the same
// ID would silently mark missing messages as synchronized.
type batchPositions struct {
	byPosition map[int64]string
	byID       map[string]int64
}

func (p *batchPositions) add(m im.Message) error {
	if m.Position < 0 || m.Position > math.MaxInt32 || m.ID == "" {
		return protocol.ErrPacket
	}
	if p.byPosition == nil {
		p.byPosition = make(map[int64]string)
		p.byID = make(map[string]int64)
	}
	if id, ok := p.byPosition[m.Position]; ok && id != m.ID {
		return protocol.ErrPacket
	}
	if pos, ok := p.byID[m.ID]; ok && pos != m.Position {
		return protocol.ErrPacket
	}
	p.byPosition[m.Position], p.byID[m.ID] = m.ID, m.Position
	return nil
}

func (p *batchPositions) through(from int32) int32 {
	for p.byPosition[int64(from)+1] != "" {
		from++
	}
	return from
}

func historyCoverage(chat string, rows []im.Message, from, end int32) (int32, error) {
	var positions batchPositions
	for _, m := range rows {
		if m.ChatID != chat || m.Position > int64(end) || positions.add(m) != nil {
			return from, protocol.ErrPacket
		}
	}
	return positions.through(from), nil
}

// Fetch missing positions from oldest to newest, in the protocol's 50-slot
// windows. The next request starts only once the UI committed the last one.
// Backfilled rows do not increment badges or trigger new-arrival alerts.
func (a *App) repair(t *thread) {
	if !t.loaded || t.repairing || (!t.chat.HasMessages && t.chat.Position <= 0) || t.chat.Position <= t.covered {
		return
	}
	l := a.live
	chat, from := t.chat, t.covered
	end := int32(min(int64(chat.Position), int64(from)+50))
	t.repairing = true
	t.gapProblem = ""
	l.job(func() func() {
		page, err := l.api.History(l.ctx, chat, strconv.Itoa(int(end)))
		return func() {
			t.repairing = false
			if !t.loaded || t.covered != from {
				a.repair(t)
				return
			}
			t.gapProblem = "部分消息尚未补齐，请刷新重试"
			if err != nil {
				l.observeAccess(err)
				return
			}
			covered, err := historyCoverage(chat.ID, page.Messages, from, end)
			if err != nil || covered != end {
				return
			}
			batch := make([]im.Message, 0, end-from)
			for _, m := range page.Messages {
				if m.Position > int64(from) {
					batch = append(batch, m)
				}
			}
			if _, err := a.syncHistory(batch); err != nil {
				return
			}
			t.covered = end
			t.gapProblem = ""
			if a.active == chat.ID {
				if err := a.reloadTimeline(false); err != nil {
					a.problem = "补拉已完成，请刷新会话"
				}
			}
			if end == t.chat.Position {
				last, err := a.db.Page(storage.Timeline{ChatID: chat.ID, ExcludeTopicOnly: true}, nil, 1)
				if err == nil && len(last.Messages) > 0 {
					a.previewLast(t, last.Messages[0])
				}
			}
			a.repair(t)
		}
	})
}
