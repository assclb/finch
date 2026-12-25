package desktop

import (
	"context"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

// Narrow windows keep the message and the discussion side by side. Closing
// the discussion restores the conversation list without replacing the chat.
func chatColumns(width float32, open bool) (float32, float32) {
	side := min(float32(292), max(float32(240), width*.285))
	if !open {
		return side, 0
	}
	topic := min(float32(430), max(float32(326), width*.33))
	if width-side-topic < 385 {
		side = 0
	}
	return side, topic
}

func (a *App) topicSidebar(c *ui.Context, width float32) {
	pal := colors(c)
	panel := ui.Column(c.Key("discussion")).Width(width).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(pal.rule).Background(pal.canvas)
	if a.pane.name == "话题" && a.pane.topic.draft != nil && a.canAttach() {
		if paths := panel.DroppedFiles(); len(paths) > 0 {
			a.attachTopic(a.pane.topic.key, paths, nil, false)
		}
		if panel.FileDragOver() {
			panel.Background(pal.selected)
		}
	}
	panel.Children(func() {
		ui.Row(c).Height(64).Shrink(0).PaddingX(16).AlignItems(ui.Center).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).DragWindow().Children(func() {
			symbol(c, "text.bubble", 17, pal.blue)
			heading := "话题"
			if a.pane.name == "话题" && a.pane.topic.key.Chat != "" {
				if p := a.people[a.pane.topic.key.Chat]; p != nil && p.name != "" {
					heading = "话题 · " + p.name
				}
			}
			ui.Text(c, heading).FontSize(16).FontWeight(650).MinWidth(0).MaxLines(1)
			ui.Spacer(c)
			if tool(c, "关闭面板", "xmark", false) {
				a.selectPanel("")
			}
		})
		if a.pane.name != "话题" {
			return
		}
		ui.Column(c).Padding(14, 14, 18).Gap(12).Grow(1).MinHeight(0).Children(func() { a.topicView(c, width) })
	})
}

type topicSource interface {
	TopicReplies(context.Context, protocol.Chat, im.Message) ([]im.Message, error)
}

type pagedTopicSource interface {
	TopicRepliesBefore(context.Context, protocol.Chat, im.Message, int) ([]im.Message, int, error)
}

func topicDefaultEnd(root im.Message) int {
	end := 49
	if root.ThreadReplies > 0 {
		end = root.ThreadReplies - 1
	}
	if root.ThreadEnd > 0 {
		end = int(root.ThreadEnd)
	}
	return end
}

func (a *App) loadRemoteTopic() {
	a.loadRemoteTopicAt(-1)
}

func (a *App) loadOlderRemoteTopic() {
	t := &a.pane.topic
	if t.remoteNextEnd < 0 {
		return
	}
	a.loadRemoteTopicAt(t.remoteNextEnd)
}

func (a *App) loadRemoteTopicAt(end int) {
	l := a.live
	t := &a.pane.topic
	root := t.root
	if l == nil || t.loading || root.Scope != "topic" || root.Removed || root.ThreadID == "" || root.ThreadID == "0" {
		return
	}
	pagedSrc, hasPaged := l.api.(pagedTopicSource)
	source, hasBase := l.api.(topicSource)
	if (!hasPaged && !hasBase) || l.inbox[root.ChatID] == nil {
		return
	}
	if end >= 0 && !hasPaged {
		return
	}
	chat := l.inbox[root.ChatID].chat
	key := t.key
	initial := end < 0
	reqEnd := end
	if initial {
		reqEnd = topicDefaultEnd(root)
	}
	t.loading, t.remoteFailed = true, false
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		var replies []im.Message
		nextEnd := -1
		var err error
		if hasPaged {
			replies, nextEnd, err = pagedSrc.TopicRepliesBefore(ctx, chat, root, reqEnd)
		} else {
			replies, err = source.TopicReplies(ctx, chat, root)
		}
		return func() {
			if &a.pane.topic != t || a.pane.name != "话题" || a.pane.topic.key != key || a.active != root.ChatID {
				return
			}
			t.loading = false
			if err == nil && len(replies) > 0 {
				var n int
				n, err = a.syncHistory(replies)
				if err == nil && n > 0 {
					err = a.reloadTimeline(false)
				}
			}
			t.remoteFailed = err != nil
			if err != nil {
				t.remoteRetryEnd = end
			} else {
				t.remoteRetryEnd = -1
			}
			if initial {
				t.fetched = err == nil
			}
			if err == nil {
				t.remoteNextEnd = nextEnd
				a.loadTopic()
			}
		}
	})
}
