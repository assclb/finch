package protocol

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

var ErrSendRejected = errors.New("飞书拒绝了这条消息")

func matchesReceipt(req *pb.Send, m *pb.Message, self string) bool {
	if m == nil || req.Chat == "" || req.Cid == "" {
		return false
	}
	chat := m.Chat
	if chat == "" {
		chat = m.Channel
	}
	return chat == req.Chat && (m.Cid == "" || m.Cid == req.Cid) && (m.Sender == "" || m.Sender == self)
}

type Draft struct {
	Sticker                        Sticker
	Attachment                     *im.Attachment
	Images                         []im.Attachment
	Key, Title, Text, Parent, Root string
	InThread                       bool
	SyncToChat                     bool
	Markdown                       bool
	Mentions                       []im.Mention
	Emotions                       []im.Fragment
}

func (c *Client) Send(ctx context.Context, chat Chat, key, parent, text string) (string, error) {
	return c.Post(ctx, chat, Draft{Key: key, Text: text, Parent: parent})
}

// The draft key stays fixed on manual retry. Each packet has its own CID.
func (c *Client) Post(ctx context.Context, chat Chat, d Draft) (string, error) {
	if c.user.ID == "" || chat.SelfID != c.user.ID || chat.ID == "" {
		return "", ErrAccount
	}
	if !c.user.CanSend {
		return "", ErrReadOnly
	}
	if strings.TrimSpace(d.Key) == "" {
		return "", errors.New("empty message key")
	}
	if d.Sticker.Key == "" && d.Attachment == nil && (len(d.Images) > 0 || (len(d.Emotions) == 0 && (d.Markdown || strings.TrimSpace(d.Title) != "" || HasMarkdownFence(d.Text)))) {
		return c.postMarkdown(ctx, chat, d)
	}
	req := &pb.Send{Chat: chat.ID, Cid: d.Key, Notify: true, Version: 1}
	if err := encodeBody(req, d); err != nil {
		return "", err
	}
	if d.Parent != "" {
		req.Parent = d.Parent
		req.Root = d.Root
		if req.Root == "" {
			req.Root = d.Parent
		}
		req.InThread = d.InThread && !chat.Thread && chat.Type == im.Group
		if req.InThread && d.SyncToChat {
			// PutMessageRequest.syncToChat = field 17 (bool)
			var extra []byte
			extra = protowire.AppendTag(extra, 17, protowire.VarintType)
			extra = protowire.AppendVarint(extra, 1)
			req.ProtoReflect().SetUnknown(extra)
		}
	}
	var resp pb.Receipt
	if err := c.call(ctx, PutMessage, req, &resp); err != nil {
		return "", err
	}
	m := resp.Message
	if !matchesReceipt(req, m, c.user.ID) {
		return "", ErrPacket
	}
	if m.Id == "-1" {
		return "", ErrSendRejected
	}
	if !validID(m.Id) {
		return "", ErrPacket
	}
	return m.Id, nil
}

// Recall requests removal of an acknowledged outgoing message. The caller
// keeps it visible until a push or subsequent history confirms the removal.
func (c *Client) Recall(ctx context.Context, m im.Message) error {
	if c.user.ID == "" || m.From != c.user.ID || m.Direction != "out" {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	if m.Removed || m.ID == "" || strings.HasPrefix(m.ID, "-") {
		return errors.New("invalid recall target")
	}
	rawReq, err := proto.Marshal(&pb.RecallRequest{Id: m.ID})
	if err != nil {
		return err
	}
	// Feishu Web Gateway acknowledges RecallMessage (cmd=9) with ackCommand (1).
	payload, _, err := c.callRaw(ctx, RecallMessage, rawReq, true)
	if err != nil {
		return err
	}
	var resp pb.RecallResponse
	if len(payload) > 0 && decode.Unmarshal(payload, &resp) != nil {
		return ErrPacket
	}
	return nil
}

func encodeBody(req *pb.Send, d Draft) error {
	if len(d.Emotions) > 0 && (d.Sticker.Key != "" || d.Attachment != nil) {
		return ErrPacket
	}
	if s := d.Sticker; s.Key != "" {
		if !validResource(s.Key) || d.Attachment != nil || len(d.Mentions) != 0 || d.Text != "" {
			return errors.New("invalid sticker draft")
		}
		req.Kind = im.StickerMessage
		// Feishu PutMessageRequest.Content carries sticker keys in file_key (field 6).
		req.Content = &pb.Body{FileKey: s.Key, StickerId: s.ID, StickerSetId: s.SetID}
		return nil
	}
	if f := d.Attachment; f != nil {
		if d.Text != "" || len(d.Mentions) > 0 || strings.TrimSpace(f.Key) == "" || f.Size < 0 {
			return errors.New("invalid attachment draft")
		}
		if f.Image {
			req.Kind, req.Content = im.ImageMessage, &pb.Body{ImageKey: f.Key, CryptoToken: f.Key}
		} else {
			if strings.TrimSpace(f.Name) == "" || strings.ContainsAny(f.Name, `/\`) {
				return errors.New("invalid file name")
			}
			req.Kind, req.Content = im.FileMessage, &pb.Body{FileKey: f.Key, FileName: f.Name, FileMime: f.MIME, FileSize: f.Size}
		}
		return nil
	}
	if strings.TrimSpace(d.Text) == "" {
		return errors.New("empty message")
	}
	rich, notifyUsers, err := encodeTextRich(d)
	if err != nil {
		return err
	}
	req.Kind, req.Content, req.NotifyUsers = 4, &pb.Body{Rich: rich}, notifyUsers
	return nil
}

func encodeTextRich(d Draft) (*pb.Rich, []int64, error) {
	spans, err := draftParts(d)
	if err != nil {
		return nil, nil, err
	}
	rich := &pb.Rich{Plain: d.Text, Elements: &pb.Elements{Nodes: make(map[string]*pb.Element)}}
	var notifyUsers []int64
	seen := map[int64]bool{}
	for _, s := range spans {
		id := rand.Text()
		node := &pb.Element{Tag: 1}
		var prop proto.Message = &pb.TextValue{Text: s.Text}
		if s.emotion != "" {
			node.Tag = 10
			prop = &pb.Emotion{Key: s.emotion}
		} else if s.UserID == "all" {
			prop = &pb.Mention{User: "all", Label: s.Text}
			node.Tag = 5
			rich.Mentions = append(rich.Mentions, id)
		} else if s.UserID != "" {
			uid, err := strconv.ParseInt(s.UserID, 10, 64)
			if err != nil || uid < 1 {
				return nil, nil, errors.New("invalid mention ID")
			}
			prop = &pb.Mention{User: s.UserID, Label: s.Text}
			node.Tag = 5
			rich.Mentions = append(rich.Mentions, id)
			if !seen[uid] {
				notifyUsers = append(notifyUsers, uid)
				seen[uid] = true
			}
		}
		node.Property, err = proto.Marshal(prop)
		if err != nil {
			return nil, nil, err
		}
		rich.Roots = append(rich.Roots, id)
		rich.Elements.Nodes[id] = node
	}
	return rich, notifyUsers, nil
}
