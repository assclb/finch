package desktop

import (
	"context"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type queuedFile struct {
	fakeTransfer
	release chan struct{}
	texts   []string
}

func (s *queuedFile) Send(_ context.Context, _ protocol.Chat, key, _ string, text string) (string, error) {
	s.keys = append(s.keys, key)
	s.texts = append(s.texts, text)
	return "text-result", nil
}

func (s *queuedFile) Post(_ context.Context, _ protocol.Chat, d protocol.Draft) (string, error) {
	s.posts = append(s.posts, d)
	<-s.release
	return "file-result", nil
}

func TestUploadDoesNotSendChangedDraft(t *testing.T) {
	for _, change := range []string{"caption", "mention", "attachments"} {
		t.Run(change, func(t *testing.T) {
			s := &queuedFile{release: make(chan struct{})}
			s.allow = true
			s.data = sampleImage(t, 100)
			a, tt := connected(t, s)
			t.Cleanup(a.CloseMedia)
			waitJobs(t, a, tt, 0)
			a.attach(nil, s.data, false)
			mediaIdle(t, a, tt)
			p := a.people[a.active]
			p.draft = "请确认"
			if change == "mention" {
				p.draft = "@同事 请确认"
				p.mentions = []im.Mention{{Name: "同事", UserID: "201"}}
			}
			if err := a.send(time.Now()); err != nil {
				t.Fatal(err)
			}
			// Submitting immediately detaches the sent batch and clears the composer.
			if p.draft != "" || len(p.attachments) != 0 || len(p.mentions) != 0 {
				t.Fatalf("composer not cleared on send: draft=%q att=%d mentions=%d", p.draft, len(p.attachments), len(p.mentions))
			}
			switch change {
			case "caption":
				p.draft = "正在编辑"
			case "mention":
				p.draft = "@同事 新的草稿"
				p.mentions = []im.Mention{{Name: "同事", UserID: "202"}}
			case "attachments":
				// A previously opened file picker may complete after the send click.
				p.attachments = append(p.attachments, &localAsset{ref: im.Attachment{Key: "later", Size: int64(len(s.data))}, sample: s.data})
			}
			close(s.release)
			waitJobs(t, a, tt, 0)
			if s.uploads != 1 || len(s.posts) != 1 || len(s.posts[0].Images) != 1 {
				t.Fatalf("expected 1 mixed image+text post, got uploads=%d posts=%+v", s.uploads, s.posts)
			}
			switch change {
			case "caption":
				if s.posts[0].Text != "请确认" || len(s.texts) != 0 || p.draft != "正在编辑" {
					t.Fatalf("expected original caption in mixed post and new draft preserved, posts=%+v texts=%v draft=%q", s.posts, s.texts, p.draft)
				}
			case "mention":
				if len(s.posts[0].Mentions) != 1 || s.posts[0].Mentions[0].UserID != "201" {
					t.Fatalf("expected original mention 201 sent in mixed post, posts=%+v", s.posts)
				}
				if p.draft != "@同事 新的草稿" || len(p.mentions) != 1 || p.mentions[0].UserID != "202" {
					t.Fatalf("new mention draft clobbered: draft=%q mentions=%+v", p.draft, p.mentions)
				}
			case "attachments":
				if s.posts[0].Text != "请确认" || len(s.texts) != 0 || len(p.attachments) != 1 || p.attachments[0].ref.Key != "later" {
					t.Fatalf("new file was consumed or original caption lost: posts=%+v texts=%v att=%+v", s.posts, s.texts, p.attachments)
				}
			}
		})
	}
}

func TestClosedPreviewIgnoresLateDecode(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	a.showAsset(a.media.items["cover"])
	a.closeViewer()
	mediaIdle(t, a, tt)
	if a.display.bitmap != nil || a.display.asset != nil || a.display.player != nil {
		t.Fatal("closed viewer reopened")
	}
}
