package desktop

import (
	"testing"

	"finch/internal/im"
)

func TestTopicMentionDisplay(t *testing.T) {
	a, tt := connected(t, &discussionService{})
	waitJobs(t, a, tt, 0)
	root := a.chat.messages[0]
	reply := root
	reply.ID, reply.Root, reply.Content = "r", root.ID, `<at user_id="123">@陈可</at> 麻烦看看`
	a.chat.previews = map[string][]im.Message{root.ID: {reply}}
	tt.Frame()
	if !tt.HasText("@陈可 麻烦看看") || tt.HasText(reply.Content) {
		t.Fatal("topic preview shows raw mention tag", tt.HasText(reply.Content))
	}
}

func TestCachedQuoteAndCardDisplay(t *testing.T) {
	a, tt := connected(t, &summaryFeed{})
	t.Cleanup(a.CloseMedia)
	tt.SetSize(1060, 680)
	waitJobs(t, a, tt, 0)
	parent := im.Message{ChatID: "a", ID: "q", Scope: "chat", From: "202", SenderName: "202", Direction: "in", Created: 21, Type: 4, Content: "<p>需要确认吗？</p>"}
	reply := parent
	reply.ID, reply.Parent, reply.From, reply.SenderName, reply.Created, reply.Content = "reply", "q", "201", "201", 22, "<p>@小周 好的</p>"
	card := reply
	card.ID, card.Parent, card.Created, card.Type = "card", "", 23, im.CardMessage
	card.Content = "运营数据看板\n[图片]\nUpgrade to the latest app version to view the content"
	card.Fragments = []im.Fragment{{Heading: true, End: 18}, {Start: 19, End: 27, Photo: &im.Attachment{Image: true, Key: "banner", Width: 1728, Height: 576}}}
	if _, err := a.db.Sync([]im.Message{parent, reply, card}); err != nil {
		t.Fatal(err)
	}
	if err := a.load("a", "", ""); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if !tt.HasText("小周  需要确认吗？") || !tt.HasText("@小周 好的") || !tt.HasText("运营数据看板") || !tt.HasText("请在飞书中查看完整卡片") {
		t.Fatal("missing resolved sender, paragraph or card")
	}
	if got, err := a.db.Get("a", "card"); err != nil || len(got.Fragments) != 1 || !got.Fragments[0].Heading {
		t.Fatal(got, err)
	}
	page, err := a.db.Search("运营数据看板", 0, nil, 10)
	if err != nil || len(page.Hits) != 1 || page.Hits[0].Preview != "运营数据看板\n请在飞书中查看完整卡片" {
		t.Fatal(page, err)
	}
	snapshot(t, tt, "compatibility")
}

func TestAutoImageDisplay(t *testing.T) {
	f := &fakeTransfer{data: sampleImage(t, 80)}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Type, m.Content, m.Updated = 2, "[图片]", 50
	m.Fragments = []im.Fragment{{Start: 0, End: len(m.Content), Photo: &im.Attachment{Image: true, Key: "picture"}}}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mediaIdle(t, a, tt)
	if a.media.remote[ref(m)]["picture"] == nil || a.display.asset != nil {
		_, button := tt.Find("下载并查看 内嵌图片 1")
		t.Fatal("expected inline thumbnail without click, manual download button", button)
	}
}

func TestAutoImageTopic(t *testing.T) {
	data, err := sampleCover()
	if err != nil {
		t.Fatal(err)
	}
	a, tt := connected(t, &fakeTransfer{data: data})
	t.Cleanup(a.CloseMedia)
	tt.SetSize(1110, 740)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Type, m.Content, m.Updated = 2, "[图片]\n新版封面，麻烦确认一下配色。", 50
	m.Scope, m.Anchor, m.ThreadID, m.ThreadReplies = "topic", m.ID, "topic", 1
	m.Fragments = []im.Fragment{{Start: 0, End: len("[图片]"), Photo: &im.Attachment{Image: true, Key: "cover", Width: 960, Height: 612}}}
	r := m
	r.ID, r.Root, r.Parent, r.Anchor, r.ThreadReplies = "reply", m.ID, m.ID, "topic", 0
	r.Created, r.Type, r.Fragments, r.ThreadOnly = 51, 4, nil, true
	r.SenderName, r.Content = "陈可", `<at user_id="123">@小安</at> 可以，就用这张吧。`
	if _, err := a.syncHistory([]im.Message{m, r}); err != nil {
		t.Fatal(err)
	}
	if err := a.open("a"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mediaIdle(t, a, tt)
	if _, ok := tt.Find("查看图片 附件.png"); !ok || !tt.HasText("@小安 可以，就用这张吧。") {
		t.Fatal("missing image or cleaned mention")
	}
	click(t, tt, "1 条回复")
	tt.Frame()
	if tt.HasText(r.Content) || len(a.pane.topic.page.Messages) != 1 || a.display.asset != nil {
		t.Fatal("bad discussion preview")
	}
	if _, ok := tt.Find("查看话题原图"); !ok || len(a.media.items) != 1 {
		t.Fatal("expected header to reuse the cached image")
	}
	snapshot(t, tt, "inline-topic")
}

func TestAutoImageCancelAndLimit(t *testing.T) {
	f := &fakeTransfer{data: sampleImage(t, 80), blockDownload: make(chan struct{})}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Type, m.Content, m.Updated = im.ImageMessage, "[图片]", 50
	m.Attachment = &im.Attachment{Image: true, Key: "big", Size: autoImageLimit + 1}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("下载并查看 [图片]"); !ok || a.media.auto.done != nil {
		t.Fatal("large image should be opt-in")
	}
	m.Attachment = &im.Attachment{Image: true, Key: "small"}
	m.Updated++
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.media.auto.done == nil || a.media.done != nil {
		t.Fatal("auto loading should not block foreground")
	}
	m.Removed, m.Type, m.Attachment = true, im.SystemMessage, nil
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	close(f.blockDownload)
	mediaIdle(t, a, tt)
	if a.media.used != 0 || len(a.media.items) > 0 {
		t.Fatal("recalled image retained")
	}
}
