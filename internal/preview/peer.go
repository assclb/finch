// Package preview simulates a local peer through the Go protocol codec.
// It has no access to windows, user files, a database or a network client.
package preview

import (
	"context"
	"errors"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

const SelfID = "u3"

var sampleUser = protocol.Account{ID: SelfID, Name: "我", CanSend: true}

// A local peer, exclusively for synthetic data. Replies enter through the
// same packet checks as a remote client and never contact an outside service.
func localPeer(command int32, handle func([]byte) (proto.Message, error)) *protocol.Client {
	return protocol.New(sampleUser, func(ctx context.Context, raw []byte) ([]byte, error) {
		var req pb.Packet
		if proto.Unmarshal(raw, &req) != nil || req.Command != command {
			return nil, protocol.ErrPacket
		}
		result, err := handle(req.Payload)
		if err != nil {
			return nil, err
		}
		data, err := proto.Marshal(result)
		if err != nil {
			return nil, err
		}
		return proto.Marshal(&pb.Packet{Cid: req.Cid, PayloadType: 1, Command: command, Payload: data})
	})
}

func previewFrame(m *pb.Message) ([]byte, error) {
	push, err := proto.Marshal(&pb.Push{Messages: map[string]*pb.Message{m.Id: m}})
	if err != nil {
		return nil, err
	}
	packet, err := proto.Marshal(&pb.Packet{Command: protocol.PushMessages, PayloadType: 1, Payload: push})
	if err != nil {
		return nil, err
	}
	return proto.Marshal(&pb.Frame{Payload: packet})
}

func imageBody(f im.Attachment) *pb.ImageBody {
	return &pb.ImageBody{Image: &pb.AvatarSet{ImageKey: f.Key, Original: &pb.Avatar{Width: int32(f.Width), Height: int32(f.Height)}}, OriginSize: uint64(f.Size)}
}

// Post round-trips the draft through both the receipt and push codecs.
func Post(chat protocol.Chat, d protocol.Draft, now time.Time) (im.Message, error) {
	var frame []byte
	peer := localPeer(protocol.PutMessage, func(data []byte) (proto.Message, error) {
		var req pb.Send
		if err := proto.Unmarshal(data, &req); err != nil {
			return nil, err
		}
		var content proto.Message = &pb.Text{Rich: req.Content.GetRich()}
		switch req.Kind {
		case im.ImageMessage:
			f := d.Attachment
			if f == nil || f.Key != req.Content.ImageKey {
				return nil, protocol.ErrPacket
			}
			content = imageBody(*f)
		case im.FileMessage:
			b := req.Content
			if d.Attachment == nil || d.Attachment.Key != b.FileKey {
				return nil, protocol.ErrPacket
			}
			content = &pb.Attachment{Key: b.FileKey, Name: b.FileName, Mime: b.FileMime, Size: b.FileSize}
		}
		body, err := proto.Marshal(content)
		if err != nil {
			return nil, err
		}
		m := &pb.Message{Id: "echo-" + req.Cid, Cid: req.Cid, Chat: req.Chat, Kind: req.Kind, Sender: SelfID,
			ChatType: int32(chat.Type), Body: body, Parent: req.Parent, Root: req.Root, Created: now.Unix()}
		if req.InThread || chat.Thread {
			m.Thread, m.ThreadMessageType = req.Root, 1
		}
		frame, err = previewFrame(m)
		return &pb.Receipt{Message: m}, err
	})
	id, err := peer.Post(context.Background(), chat, d)
	if err != nil {
		return im.Message{}, err
	}
	rows, err := protocol.DecodeFrame(frame, SelfID)
	if err != nil {
		return im.Message{}, err
	}
	if len(rows) != 1 || rows[0].ID != id || rows[0].ClientID != d.Key {
		return im.Message{}, errors.New("missing preview echo")
	}
	rows[0].ChatName = chat.Name
	if attachment := d.Attachment; attachment != nil && rows[0].Attachment != nil && rows[0].Attachment.Image {
		rows[0].Attachment.Name = attachment.Name
	}
	return rows[0], nil
}

func Recall(m im.Message) (im.Message, error) {
	var frame []byte
	peer := localPeer(protocol.RecallMessage, func(data []byte) (proto.Message, error) {
		var request pb.RecallRequest
		if err := proto.Unmarshal(data, &request); err != nil {
			return nil, err
		}
		var err error
		frame, err = previewFrame(&pb.Message{Id: request.Id, Sender: SelfID, Chat: m.ChatID, ChatType: int32(m.ChatType), Created: m.Created, Removed: true})
		return &pb.RecallResponse{}, err
	})
	if err := peer.Recall(context.Background(), m); err != nil {
		return im.Message{}, err
	}
	rows, err := protocol.DecodeFrame(frame, SelfID)
	if err != nil || len(rows) != 1 || rows[0].ID != m.ID || !rows[0].Removed {
		return im.Message{}, protocol.ErrPacket
	}
	rows[0].ChatName = m.ChatName
	return rows[0], nil
}
