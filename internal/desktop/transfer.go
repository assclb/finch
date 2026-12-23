package desktop

import (
	"context"
	"errors"
	"io"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type mediaSender interface {
	Upload(context.Context, protocol.Chat, im.Attachment, io.Reader) (string, error)
	draftSender
}
type mediaSource interface {
	Download(context.Context, im.Message) (io.ReadCloser, error)
}

func (a *App) canAttach() bool {
	if a.live == nil {
		return true
	}
	_, ok := a.live.api.(mediaSender)
	return ok && a.live.canSend(a.active)
}

func (a *App) bindAsset(m im.Message, f *localAsset) {
	if a.media.remote == nil {
		a.media.remote = make(map[messageRef]map[string]*localAsset)
	}
	id := ref(m)
	if a.media.remote[id] == nil {
		a.media.remote[id] = make(map[string]*localAsset)
	}
	a.media.remote[id][m.Attachment.Key] = f
}

func (a *App) releaseRemote(id messageRef) {
	if a.media.auto.current.id == id {
		a.media.auto.cancel()
	}
	if d := a.media.downloading; d != nil && *d == id {
		a.media.downloading = nil
		a.media.download.stop()
	}
	for _, f := range a.media.remote[id] {
		if a.display.asset == f {
			a.closeViewer()
		}
		a.media.remove(f.ref.Key)
	}
	delete(a.media.remote, id)
}

func (a *App) download(source mediaSource, m im.Message) {
	if a.media.done != nil {
		return
	}
	ref := *m.Attachment
	budget := maxSessionBytes - a.media.used
	if ref.Size > min(maxObjectBytes, budget) {
		a.problem = errLimit.Error()
		return
	}
	id := messageRef{m.ChatID, m.ID}
	a.media.downloading = &id
	task := newProgress(a.live.ctx, ref.Size)
	a.media.download = task
	ctx := task.ctx
	a.mediaJob("正在下载附件…", func() func() {
		f, err := a.media.spool.fetch(source, m, task, budget)
		return func() {
			valid := a.media.downloading == &id && ctx.Err() == nil
			a.media.downloading = nil
			a.media.download = nil
			task.stop()
			if err != nil || !valid {
				a.live.observeAccess(err)
				if f != nil {
					f.discard()
				}
				if valid && a.active == m.ChatID {
					a.problem = "附件下载或校验失败，请重试"
				}
				return
			}
			f.downloaded = true
			a.media.add(f)
			a.bindAsset(m, f)
			if a.active == m.ChatID {
				a.showAsset(f)
			}
		}
	})
}

func (s *spool) fetch(source mediaSource, m im.Message, task *progress, budget int64) (*localAsset, error) {
	ref := *m.Attachment
	name := ref.Name
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") || name == "." || name == ".." {
		name = "附件"
	}
	in, err := source.Download(task.ctx, m)
	var f *localAsset
	if err == nil {
		defer in.Close()
		f, err = s.snapshot(name, measured{task, in}, !ref.Image, budget)
		if err == nil && ((ref.Size > 0 && f.ref.Size != ref.Size) || f.ref.Image != ref.Image) {
			err = errors.New("unexpected media")
		}
		if err == nil && ref.Image && !pictureExtension(name) {
			f.ref.Name = name + map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}[f.ref.MIME]
		}
	}
	return f, err
}

func uploadFile(sender mediaSender, chat protocol.Chat, task *progress, f *localAsset, ref im.Attachment) (string, error) {
	in, err := f.open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	ref.Key = ""
	key, err := sender.Upload(task.ctx, chat, ref, measured{task, in})
	if err != nil {
		return "", err
	}
	if key == "" {
		return "", protocol.ErrPacket
	}
	return key, nil
}

func uploadWarning(err error, key string) string {
	switch {
	case errors.Is(err, protocol.ErrPartChecksum):
		return "文件分块校验失败，已保留草稿，请重试"
	case errors.Is(err, protocol.ErrMediaSize):
		return "文件为空或大小发生变化，请重新选择"
	case key != "":
		return "未确认附件发送结果，已保留草稿，请刷新核对"
	case errors.Is(err, context.Canceled):
		return "已取消上传，草稿已保留"
	default:
		return "附件上传失败，已保留草稿"
	}
}
