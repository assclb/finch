package desktop

import (
	"fmt"
	"time"

	"finch/internal/preview"
	"finch/internal/im"
	"finch/internal/im/storage"
)

type contact struct {
	emoji                     emojiDraft
	notices                   []notice
	edit                      *messageEdit
	topicDrafts               map[string]*topicDraft
	readers                   map[string][]string
	started                   int64
	description, announcement string
	mentions                  []im.Mention
	anchor                    string
	muted                     bool
	external                  bool
	attachments               []*localAsset
	name                      string
	members                   int
	unread                    int
	pinned                    bool
	pinOrder                  int64
	title                     string
	draft                     string
	reply                     im.Message
}

type sample struct {
	key           string
	name          string
	count, unread int
	sender, text  string
}

var samples = []sample{
	{"studio", "产品设计组", 8, 0, "林小满", "那就用第二版吧，我把源文件同步到群里。"},
	{"lin", "林小满", 1, 2, "林小满", "刚更新了组件库，帮忙看下？"},
	{"release", "客户端研发", 15, 4, "陆扬", "新版打包好了，可以开始测试了"},
	{"yang", "陆扬", 1, 0, "陆扬", "好，下午一起过一遍"},
	{"team", "全员公告", 56, 1, "许知夏", "周五下午三点，全员分享会"},
	{"xu", "许知夏", 1, 0, "许知夏", "[文件] 插画规范.txt"},
	{"coffee", "咖啡小分队", 6, 3, "周闻", "楼下新店开了，有人一起吗？"},
	{"zhou", "周闻", 1, 0, "周闻", "明天见 👋"},
	{"notes", "我的笔记", 1, 0, "我", "记得整理这周的评审笔记"},
	{"club", "周末徒步", 12, 0, "陆扬", "周六早上八点地铁口见"},
}

const artID = "studio-covers"
const coverCaption = "[图片] 夏日海岸 · 两版封面"

func NewPreview(db *storage.Store, now time.Time) (*App, error) {
	a := &App{pane: &panelState{}, db: db, people: map[string]*contact{}, prefs: DefaultPreferences()}
	var batch []im.Message
	for i, s := range samples {
		a.people[s.key] = &contact{name: s.name, members: s.count, unread: s.unread, pinned: i == 0}
		if s.key == "studio" {
			a.people[s.key].description = "产品设计组 · 界面与插画评审"
			a.people[s.key].announcement = "本周五前确认夏日海岸封面，定稿请发到群里。"
		}
		stamp := now.Truncate(time.Minute).Add(-time.Duration(1+i*i*3) * time.Minute)
		add := func(id, who, text string, age int, kind int) {
			m := im.Message{ID: id, ChatID: s.key, ChatName: s.name, ChatType: im.Direct, Type: kind,
				SenderName: who, Scope: "chat", Direction: "in", Content: text, Created: stamp.Add(-time.Duration(age) * time.Minute).Unix()}
			if s.count > 1 {
				m.ChatType = im.Group
			}
			if who == "我" {
				m.Direction = "out"
			}
			batch = append(batch, m)
		}
		if i == 0 {
			add("brief", "林小满", "首页的季节封面出了两版，大家更喜欢哪一张？", 12, 4)
			add(artID, "林小满", coverCaption, 12, 5)
			add("feedback", "陆扬", "我选右边，暖色那张更有夏天的感觉。", 9, 4)
			add("choice", "我", "我也选第二版，标题放在左上角，留白刚好。", 6, 4)
			batch[len(batch)-1].Parent = artID
		} else {
			for j := s.unread - 1; j > 0; j-- {
				add(fmt.Sprintf("prior-%d", j), s.sender, []string{"", "你那边方便吗？", "有个小更新", "大家下午好"}[j], j, 4)
			}
		}
		if s.key == "notes" {
			m, e := preview.SamplePost(a.chatInfo(s.key), stamp)
			if e != nil {
				return nil, e
			}
			batch = append(batch, m)
		}
		if s.key == "team" {
			m, e := preview.SampleCard(a.chatInfo(s.key), stamp)
			if e != nil {
				return nil, e
			}
			m.SenderName = "活动助手"
			batch = append(batch, m)
		}
		if s.key == "xu" {
			add("intro", s.sender, "这是定稿和导出规范，原图可以直接保存。", 1, 4)
			batch[len(batch)-1].From = "xu"
			rows, err := a.sampleMedia(stamp)
			if err != nil {
				return nil, err
			}
			batch = append(batch, rows...)
		} else {
			add("last", s.sender, s.text, 0, 4)
		}
	}
	if _, err := db.Save(batch); err != nil {
		return nil, err
	}
	history, err := preview.History(now)
	if err != nil {
		return nil, err
	}
	if _, err := db.Save(history); err != nil {
		return nil, err
	}
	if err := a.refresh(); err != nil {
		return nil, err
	}
	if err := a.open("studio"); err != nil {
		return nil, err
	}
	return a, nil
}
