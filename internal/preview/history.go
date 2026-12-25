package preview

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

// Serve the synthetic timeline as three position-based Protobuf pages.
func History(now time.Time) ([]im.Message, error) {
	projects := []string{"快捷键", "表情选择", "图片缩放", "置顶会话", "引用回复", "多行输入", "浅色外观", "会话列表", "离线缓存", "断线恢复", "未读计数", "历史搜索"}
	updates := []string{
		"%s的验收稿发出来了，先看一下交互。",
		"我来补%s的测试样例。",
		"这次也要测一下小窗口下的%s。",
		"%s在本地跑过一轮了。",
		"刚收到关于%s的反馈，下午改好。",
		"已经更新了%s的实现，可以试一下了。",
		"我在两台设备上对比了%s，表现一致。",
		"%s的回归用例都通过了。",
		"%s的说明已经放进更新日志。",
		"收到，%s可以合入下一版。",
	}
	names := []string{"陆扬", "林小满", "许知夏", "我"}
	chat := protocol.Chat{ID: "release", Name: "客户端研发", Type: im.Group, SelfID: SelfID, Position: int32(len(projects) * len(updates))}
	peer := localPeer(protocol.PullPositions, func(raw []byte) (proto.Message, error) {
		var req pb.HistoryRequest
		if err := proto.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		page := &pb.History{Messages: make(map[int32]*pb.Message)}
		for _, pos := range req.Positions {
			if pos < 1 {
				continue
			}
			i := int(pos) - 1
			day, step := i/len(updates), i%len(updates)
			at := now.AddDate(0, 0, day-len(projects)).Add(time.Duration(step) * 7 * time.Minute)
			content, err := proto.Marshal(&pb.Text{Text: fmt.Sprintf(updates[step], projects[day])})
			if err != nil {
				return nil, err
			}
			m := &pb.Message{Id: "sample-" + strconv.Itoa(i), Chat: req.Chat, Kind: 4, Created: at.Unix(), Position: pos, Sender: "u" + strconv.Itoa(i%4), Body: content}
			if step == 9 {
				m.Parent = "sample-" + strconv.Itoa(i-1)
			}
			page.Messages[pos] = m
		}
		return page, nil
	})
	var rows []im.Message
	token := ""
	for {
		page, err := peer.History(context.Background(), chat, token)
		if err != nil {
			return nil, err
		}
		for i, m := range page.Messages {
			page.Messages[i].SenderName = names[(m.Position-1)%4]
		}
		rows = append(rows, page.Messages...)
		if page.Next == "" {
			return rows, nil
		}
		token = page.Next
	}
}
