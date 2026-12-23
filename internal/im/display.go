package im

import (
	"encoding/json"
	"strings"
)

var labels = map[int]string{
	2: "富文本", 3: "文件", 4: "文本", 5: "图片", 6: "系统消息", 7: "语音", 8: "邮件", 9: "群名片",
	10: "表情包", 11: "合并转发", 12: "日程", 13: "云文档", 14: "卡片", 15: "视频", 16: "日程",
	17: "红包", 18: "日程", 19: "视频会议", 20: "位置", 22: "红包", 23: "名片", 24: "任务",
	25: "文件夹", 27: "投票", 28: "链接",
}

func display(kind int, summary string, data json.RawMessage) string {
	var body struct {
		Text     string                             `json:"text"`
		Title    string                             `json:"title"`
		Name     string                             `json:"name"`
		Location struct{ Name, Description string } `json:"locationDescription"`
	}
	// Older records may contain an opaque string instead of a structured body.
	if len(data) > 0 && data[0] == '{' {
		_ = json.Unmarshal(data, &body)
	}
	marker := Placeholder(kind)
	switch kind {
	case 5, 7:
		return marker
	case 3, 15:
		return strings.TrimSpace(marker + " " + body.Name)
	case 20:
		if body.Location.Name != "" {
			return strings.TrimSpace(marker + " " + body.Location.Name + " " + body.Location.Description)
		}
	}
	if summary != "" {
		return summary
	}
	switch kind {
	case 2:
		return strings.TrimSpace(strings.TrimSpace(marker+" "+body.Title) + "\n" + body.Text)
	case 4:
		return body.Text
	default:
		return marker
	}
}

func Placeholder(kind int) string {
	label := labels[kind]
	if label == "" {
		label = "未知消息"
	}
	return "[" + label + "]"
}
