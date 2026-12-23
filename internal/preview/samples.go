package preview

import (
	"strconv"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func SampleAttachment(chat protocol.Chat, f im.Attachment, stamp time.Time) (im.Message, error) {
	var content proto.Message = &pb.Attachment{Key: f.Key, Name: f.Name, Mime: f.MIME, Size: f.Size}
	kind := int32(im.FileMessage)
	if f.Image {
		kind = im.ImageMessage
		content = imageBody(f)
	}
	body, err := proto.Marshal(content)
	if err != nil {
		return im.Message{}, err
	}
	frame, err := previewFrame(&pb.Message{Id: "sample-" + f.Key, Chat: chat.ID, Sender: chat.ID, ChatType: int32(chat.Type), Kind: kind, Created: stamp.Unix(), Body: body})
	if err != nil {
		return im.Message{}, err
	}
	rows, err := protocol.DecodeFrame(frame, SelfID)
	if err != nil || len(rows) != 1 {
		return im.Message{}, protocol.ErrPacket
	}
	rows[0].SenderName, rows[0].ChatName = chat.Name, chat.Name
	if rows[0].Attachment != nil {
		rows[0].Attachment.Name = f.Name
	}
	return rows[0], nil
}

// A local post with text, an inline image, a link and a code block.
func SamplePost(chat protocol.Chat, stamp time.Time) (im.Message, error) {
	rich := &pb.Rich{Elements: &pb.Elements{Nodes: map[string]*pb.Element{}}}
	for i, part := range []struct {
		tag  int32
		prop proto.Message
	}{
		{1, &pb.TextValue{Text: "封面原图与导出参数"}},
		{2, &pb.InlinePhoto{Original: "cover", Width: 960, Height: 612}},
		{31, &pb.Code{Text: "width = 960\nheight = 612"}},
		{6, &pb.Link{Href: "https://www.feishu.cn/", Text: "飞书官网", Custom: true}},
	} {
		id := strconv.Itoa(i + 1)
		data, err := proto.Marshal(part.prop)
		if err != nil {
			return im.Message{}, err
		}
		rich.Elements.Nodes[id] = &pb.Element{Tag: part.tag, Property: data}
		rich.Roots = append(rich.Roots, id)
	}
	return sampleRich(stamp, chat, "rich-demo", SelfID, 2, &pb.Post{Title: "夏日海岸", Rich: rich})
}

func SampleCard(chat protocol.Chat, stamp time.Time) (im.Message, error) {
	link, err := proto.Marshal(&pb.Link{Href: "https://www.feishu.cn/", Text: "飞书官网", Custom: true})
	if err != nil {
		return im.Message{}, err
	}
	details, err := proto.Marshal(&pb.TextValue{Text: "周五 15:00 – 16:00  ·  三楼多功能厅\n一起聊聊封面选稿和插画导出。\n"})
	if err != nil {
		return im.Message{}, err
	}
	card := &pb.Card{
		Header: &pb.Header{MainTitle: "设计分享会 · 夏日海岸"},
		Rich: &pb.Rich{Roots: []string{"1", "2"}, Elements: &pb.Elements{Nodes: map[string]*pb.Element{
			"1": {Tag: 1, Property: details}, "2": {Tag: 6, Property: link},
		}}},
	}
	return sampleRich(stamp, chat, "card-demo", "announcement", im.CardMessage, card)
}

func sampleRich(stamp time.Time, chat protocol.Chat, id, sender string, kind int32, body proto.Message) (im.Message, error) {
	data, err := proto.Marshal(body)
	if err != nil {
		return im.Message{}, err
	}
	frame, err := previewFrame(&pb.Message{Id: id, Chat: chat.ID, ChatType: int32(chat.Type), Sender: sender, Kind: kind, Body: data, Created: stamp.Unix() - 60})
	if err != nil {
		return im.Message{}, err
	}
	rows, err := protocol.DecodeFrame(frame, SelfID)
	if err != nil || len(rows) != 1 {
		return im.Message{}, protocol.ErrPacket
	}
	rows[0].ChatName = chat.Name
	return rows[0], nil
}
