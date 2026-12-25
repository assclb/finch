package desktop

import (
	"slices"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type attachRequest struct {
	chatID    string
	topicRoot string
	paths     []string
	data      []byte
	asFile    bool
}

type mediaSession struct {
	auto        automaticImages
	rebuilding  chan func()
	cleanup     string
	download    *progress
	remote      map[messageRef]map[string]*localAsset
	downloading *messageRef
	spool       spool
	items       map[string]*localAsset
	used        int64
	done        chan func()
	status      string
	attachQueue []attachRequest
	thumbs      map[string]*ui.Bitmap
	order       []string
	motion      timelineMotion
	wake        func()
}

func (m *mediaSession) add(f *localAsset) {
	if m.items == nil {
		m.items = make(map[string]*localAsset)
	}
	f.thumbSize = thumbSize(f)
	m.items[f.ref.Key] = f
	m.used += f.ref.Size
}
func (m *mediaSession) remove(key string) {
	if f := m.items[key]; f != nil {
		f.discard()
		m.forget(f)
	}
}
func (m *mediaSession) forget(f *localAsset) {
	key := f.ref.Key
	m.motion.forgetFile(key)
	if m.items[key] == f {
		m.used -= f.ref.Size
		delete(m.items, key)
		delete(m.thumbs, key)
		if i := slices.Index(m.order, key); i >= 0 {
			m.order = slices.Delete(m.order, i, i+1)
		}
	}
}

func (a *App) CloseMedia() {
	a.closeViewer()
	a.voice.stop()
	a.media.auto.cancel()
	if task := a.media.download; task != nil {
		task.stop()
	}
	a.media.spool.close()
	a.media.motion.stopAll()
	a.stickers.motion.stop()
	a.stickers.shelf.close()
}

func (a *App) wakeMedia() {
	a.wakeMu.Lock()
	fn := a.wakeFn
	a.wakeMu.Unlock()
	if fn != nil {
		fn(a.updateMedia)
	}
}

// One transfer or full-size decode at a time. UI changes run only in View.
func (a *App) mediaJob(status string, work func() func()) {
	if a.media.done != nil {
		a.problem = "请等当前附件处理完成"
		return
	}
	a.media.auto.cancel()
	a.problem = ""
	done := make(chan func(), 1)
	a.media.done, a.media.status = done, status
	go func() {
		done <- work()
		a.wakeMedia()
	}()
}

func (a *App) updateMedia() {
	auto := &a.media.auto
	if auto.current.id.Chat != a.active || a.hidden {
		auto.cancel()
	}
	select {
	case finish := <-auto.done:
		finish()
		auto.current, auto.task, auto.done = imageRequest{}, nil, nil
	default:
	}
	select {
	case finish := <-a.media.rebuilding:
		a.media.rebuilding = nil
		finish()
	default:
	}
	select {
	case finish := <-a.media.done:
		a.media.done = nil
		a.media.status = ""
		a.problem = ""
		finish()
		a.drainAttachQueue()
	default:
	}
}
func (a *App) scheduleMedia(c *ui.Context) {
	if a.media.done != nil || a.media.rebuilding != nil || a.media.auto.done != nil {
		if !a.hasWake() || a.media.download != nil {
			c.After(50 * time.Millisecond)
		}
	}
}

func (a *App) drainAttachQueue() {
	for a.media.done == nil && len(a.media.attachQueue) > 0 {
		req := a.media.attachQueue[0]
		a.media.attachQueue[0] = attachRequest{}
		a.media.attachQueue = a.media.attachQueue[1:]
		if len(a.media.attachQueue) == 0 {
			a.media.attachQueue = nil
		}
		if req.topicRoot != "" {
			a.attachTopic(messageRef{Chat: req.chatID, ID: req.topicRoot}, req.paths, req.data, req.asFile)
		} else {
			a.attachFor(req.chatID, req.paths, req.data, req.asFile)
		}
	}
}

func (a *App) paste(svc ui.Services) bool {
	d := svc.ReadClipboardData(transfer.FileList, transfer.PNG)
	if _, err := d.Read(transfer.FileList); err == nil {
		if paths, _ := d.Files(); len(paths) > 0 {
			a.attach(paths, nil, false)
			return true
		}
	}
	if data, err := d.Read(transfer.PNG); err == nil && len(data) > 0 {
		a.attach(nil, data, false)
		return true
	}
	return false
}

func (a *App) attach(paths []string, data []byte, asFile bool) {
	a.attachFor(a.active, paths, data, asFile)
}

func (a *App) enqueueAttach(req attachRequest) bool {
	var queuedBytes int64
	for _, q := range a.media.attachQueue {
		queuedBytes += int64(len(q.data))
	}
	if len(a.media.attachQueue) >= 16 || queuedBytes+int64(len(req.data)) > 64<<20 {
		return false
	}
	a.media.attachQueue = append(a.media.attachQueue, req)
	return true
}

func (a *App) attachFor(chatID string, paths []string, data []byte, asFile bool) {
	p := a.people[chatID]
	if p == nil || !a.canAttach() {
		return
	}
	paths = slices.Clone(paths)
	if a.media.done != nil {
		if len(paths) > 0 || len(data) > 0 {
			if !a.enqueueAttach(attachRequest{
				chatID: chatID,
				paths:  paths,
				data:   slices.Clone(data),
				asFile: asFile,
			}) {
				a.problem = "待处理附件队列已满，请稍候再粘贴"
			}
		} else {
			a.problem = "请等当前附件处理完成"
		}
		return
	}
	pick := a.PickFiles
	remaining, budget := maxDraftFiles-len(p.attachments), maxSessionBytes-a.media.used
	a.mediaJob("正在准备附件…", func() func() {
		fail := func(msg string) func() { return func() { a.problem = msg } }
		if len(data) > 0 {
			paths = []string{""}
		} else if len(paths) == 0 {
			if pick == nil {
				return fail("无法打开文件选择器")
			}
			var err error
			paths, err = pick(!asFile)
			if err != nil {
				return fail("无法选择文件")
			}
		}
		if len(paths) > remaining {
			return fail("每条草稿最多添加 8 个附件")
		}
		var files []*localAsset
		for _, path := range paths {
			f, err := a.media.spool.importOne(path, data, asFile, budget)
			if err != nil {
				for _, item := range files {
					item.discard()
				}
				return fail(err.Error())
			}
			budget -= f.ref.Size
			files = append(files, f)
		}
		return func() {
			for _, f := range files {
				a.media.add(f)
				p.attachments = append(p.attachments, f)
			}
			if a.active == chatID && len(files) > 0 {
				a.input.focusDraft = true
			}
		}
	})
}

func (a *App) saveAsset(f *localAsset) {
	save := a.SaveFile
	if save == nil {
		a.problem = "无法打开保存窗口"
		return
	}
	a.mediaJob("正在另存…", func() func() {
		path, err := save(f.ref.Name)
		if err == nil && path != "" {
			err = f.save(path)
		}
		return func() {
			if err != nil {
				a.problem = "保存失败，请检查目标位置"
			}
		}
	})
}
