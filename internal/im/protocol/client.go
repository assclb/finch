// Package protocol implements the chat subset of Finch IM protobuf protocol.
// Authentication and connection ownership belong to the caller.
package protocol

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

const (
	ackCommand             = 1
	PutMessage             = 5
	PushMessages           = 6
	RecallMessage          = 9
	PutChat                = 13
	PullPositions          = 43
	PullChatChatters       = 44
	DeleteChatChatter      = 45
	PullMembers            = 46
	PutChatChatter         = 47
	PatchChatSetting         = 60
	PatchGroupChat           = 72
	PullEmojiResourcesByKeys = 143
	PullFeed                 = 1000
	ConfirmDeleteFeedCards = 1025
	PutShortcuts           = 1100
	DeleteShortcuts        = 1101
	PullShortcuts          = 1103
	PullUserProfile        = 5017
	PullTopic              = 8109
	PullTopicSummaries     = 8111
	UniversalSearch        = 11021
	EditMessage            = 900010
	PullChatTopNotice      = 1103702
	maxPacket              = 8 << 20
)

var (
	ErrAccount  = errors.New("当前账号与会话不匹配")
	ErrReadOnly = errors.New("当前账号只读")
	ErrPacket   = errors.New("invalid IM packet")
	decode      = proto.UnmarshalOptions{DiscardUnknown: true, RecursionLimit: 40}
)

type Account struct {
	AvatarURL string
	ID, Name  string
	CanSend   bool
}
type Chat struct {
	Owner, Description, Announcement string
	AvatarURL                        string
	ID, Name, SelfID, PeerID         string
	Type, Members, Users, Unread     int
	Position                         int32
	HasMessages                      bool
	Thread                           bool
	Muted                            bool
	MutedKnown                       bool
	External                         bool
	ThreadFeed                       *ThreadFeed
	Last                             im.Message
}
type Inbox struct {
	Account Account
	Chats   []Chat
	Next    string
}
type HistoryPage struct {
	Messages []im.Message
	Next     string
}

// Exchange takes one encoded Packet and returns its response Packet.
type Exchange func(context.Context, []byte) ([]byte, error)

type Client struct {
	user        Account
	exchange    Exchange
	heartbeat   time.Duration
	readTimeout time.Duration
	actionHTTP  *http.Client
	actionCSRF  func() string
}

func New(user Account, exchange Exchange) *Client { return &Client{user: user, exchange: exchange} }

// WithCardActionHTTP enables HTTP GET/POST Feishu card action callbacks (such as actionv2).
func (c *Client) WithCardActionHTTP(client *http.Client, csrf func() string) *Client {
	if c != nil {
		c.actionHTTP = client
		c.actionCSRF = csrf
	}
	return c
}

func (c *Client) call(ctx context.Context, cmd int32, request, response proto.Message) error {
	if c.user.ID == "" || c.exchange == nil {
		return ErrAccount
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, err := proto.Marshal(request)
	if err != nil {
		return err
	}
	id := rand.Text()
	wire, err := proto.Marshal(&pb.Packet{Command: cmd, PayloadType: 1, Cid: id, Payload: payload})
	if err != nil {
		return err
	}
	trace := feedTrace(ctx)
	if trace != nil {
		*trace = FeedTrace{stage: "request", Expected: cmd}
	}
	raw, err := c.exchange(ctx, wire)
	if err != nil {
		return err
	}
	var p pb.Packet
	switch {
	case len(raw) == 0:
		trace.mark("envelope_empty")
		return ErrPacket
	case len(raw) > maxPacket:
		trace.mark("envelope_size")
		return ErrPacket
	case decode.Unmarshal(raw, &p) != nil:
		trace.mark("envelope_decode")
		return ErrPacket
	}
	// The status is diagnostic only. A mismatched response still fails
	// before any payload is consumed or used to update application state.
	if trace != nil {
		trace.IMStatus, trace.Received, trace.Format = p.Status, p.Command, p.PayloadType
	}
	// ACK can carry a synchronous read result. For reactions it only
	// acknowledges receipt, so the caller must read back the state.
	readAck := p.Command == ackCommand && IsReadCommand(cmd)
	reactionAck := p.Command == ackCommand && IsReactionWrite(cmd)
	sendAck := p.Command == ackCommand && cmd == PutMessage
	switch {
	case p.Command != cmd && !readAck && !reactionAck && !sendAck:
		trace.mark("envelope_command")
		return ErrPacket
	case p.PayloadType != 1:
		trace.mark("envelope_format")
		return ErrPacket
	case p.Cid != id:
		trace.mark("envelope_id")
		return ErrPacket
	case p.Status != 0:
		trace.mark("im_status")
		return fmt.Errorf("IM command %d returned status %d", cmd, p.Status)
	}
	if reactionAck {
		trace.mark("reaction_ack")
		return errReactionAck
	}
	trace.mark("payload")
	opts := decode
	if cmd == PullFeed || cmd == PullChats || cmd == pullPackets {
		opts.DiscardUnknown = false
	}
	if err := opts.Unmarshal(p.Payload, response); err != nil {
		return err
	}
	// An empty ACK only confirms transport. Require a correlated message
	// before treating an ACK as a PutMessage response.
	if sendAck {
		req, ok := request.(*pb.Send)
		resp, decoded := response.(*pb.Receipt)
		if !ok || !decoded || !matchesReceipt(req, resp.GetMessage(), c.user.ID) || resp.Message.Cid != req.Cid {
			return ErrPacket
		}
	}
	if readAck && !hasReadResult(cmd, request, response) {
		trace.mark("ack_content")
		return ErrPacket
	}
	return nil
}

func (c *Client) callRaw(ctx context.Context, cmd int32, payload []byte, allowAck bool) ([]byte, bool, error) {
	if c.user.ID == "" || c.exchange == nil {
		return nil, false, ErrAccount
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	id := rand.Text()
	wire, err := proto.Marshal(&pb.Packet{Command: cmd, PayloadType: 1, Cid: id, Payload: payload})
	if err != nil {
		return nil, false, err
	}
	raw, err := c.exchange(ctx, wire)
	if err != nil {
		return nil, false, err
	}
	var p pb.Packet
	if len(raw) == 0 || len(raw) > maxPacket || decode.Unmarshal(raw, &p) != nil {
		return nil, false, ErrPacket
	}
	isAck := p.Command == ackCommand && allowAck
	switch {
	case p.Command != cmd && !isAck:
		return nil, false, ErrPacket
	case p.PayloadType != 1 || p.Cid != id:
		return nil, false, ErrPacket
	case p.Status != 0:
		return nil, false, fmt.Errorf("IM command %d returned status %d", cmd, p.Status)
	}
	return p.Payload, isAck, nil
}

// IsReadCommand restricts generic read receipts to explicit lookup commands.
func IsReadCommand(cmd int32) bool {
	return cmd == PullReaderStates || cmd == PullReactions || cmd == PullStickers || cmd == PullEmojiResourcesByKeys || cmd == PullFeed || cmd == PullPositions || cmd == PullChats || cmd == PullChatChatters || cmd == PullMembers || cmd == PullShortcuts || cmd == PullUserProfile || cmd == PullTopic || cmd == PullTopicSummaries || cmd == UniversalSearch || cmd == pullByID || cmd == pullPackets || cmd == PullChatTopNotice
}

func hasReadResult(cmd int32, request, response proto.Message) bool {
	switch v := response.(type) {
	case *pb.ReaderStates:
		req, ok := request.(*pb.ReadTargets)
		if !ok || cmd != PullReaderStates {
			return false
		}
		for _, pair := range req.Pairs {
			if v.States[pair.Id] != nil {
				return true
			}
		}
		return false
	case *pb.ReactionList:
		req, ok := request.(*pb.ReactionQuery)
		if !ok || cmd != PullReactions {
			return false
		}
		for _, m := range v.Messages {
			if slices.Contains(req.Ids, m.GetId()) {
				return true
			}
		}
		return false
	case *pb.StickerList:
		return cmd == PullStickers && len(v.Stickers) > 0
	case *pb.Feed:
		return cmd == PullFeed && len(v.Cards) > 0
	case *pb.MemberResponse:
		req, ok := request.(*pb.MemberRequest)
		if cmd != PullMembers || !ok {
			return false
		}
		for _, id := range req.Ids {
			if member := v.Members[id]; member != nil && member.Id == id && id != "" {
				return true
			}
		}
		return false
	case *pb.ShortcutsResponse:
		return cmd == PullShortcuts && (len(v.Shortcuts) > 0 || v.Version > 0)
	case *pb.TopicSummariesResponse:
		return cmd == PullTopicSummaries && (len(v.Threads) > 0 || len(v.Excerpts) > 0 || len(v.LastReplies) > 0)
	case *pb.TopicResponse:
		req, ok := request.(*pb.TopicRequest)
		return ok && cmd == PullTopic && (len(v.Messages) > 0 || v.Thread != "" && v.Thread == req.Thread)
	case *pb.History:
		return cmd == PullPositions && len(v.Messages) > 0
	case *pb.ChatBatch:
		return cmd == PullChats && len(v.Chats) > 0
	case *pb.MessageBatch:
		return cmd == pullByID && len(v.Messages) > 0
	case *pb.PacketBatch:
		return cmd == pullPackets && len(v.Packets) > 0
	default:
		return false
	}
}

func (c *Client) List(ctx context.Context, expected, token string) (Inbox, error) {
	if expected != "" && expected != c.user.ID {
		return Inbox{}, ErrAccount
	}
	trace := feedTrace(ctx)
	trace.mark("cursor")
	req := &pb.FeedRequest{Type: 1, Pull: 1, Count: 100}
	if token != "" {
		cursor, err := strconv.ParseInt(token, 10, 64)
		if err != nil || cursor <= 0 {
			return Inbox{}, ErrPacket
		}
		req.Cursor = cursor
		req.Pull = 2
	}
	var page pb.Feed
	if err := c.call(ctx, PullFeed, req, &page); err != nil {
		return Inbox{}, err
	}
	box := Inbox{Account: c.user}
	if page.Next > 0 {
		if page.Next == req.Cursor {
			trace.mark("next_cursor")
			return Inbox{}, ErrPacket
		}
		box.Next = strconv.FormatInt(page.Next, 10)
	}
	trace.mark("folder")
	if err := c.expandBoxes(ctx, &page); err != nil {
		if trace != nil {
			trace.Folder = true
		}
		return Inbox{}, err
	}
	feedThreads := decodeFeedThreads(page.ProtoReflect().GetUnknown())
	seen := make(map[string]bool)
	for _, card := range page.Cards {
		if card.Hidden || card.Status == 3 || card.Id == "" {
			continue
		}
		if card.Type == FeedCardTypeMsgThread {
			key := ThreadFeedIDPrefix + card.Id
			if seen[key] {
				continue
			}
			if th, ok := feedThreads[card.Id]; ok {
				if chat, ok := c.buildThreadFeedChat(card, th, &page); ok {
					seen[key] = true
					box.Chats = append(box.Chats, chat)
				}
			}
			continue
		}
		if card.Type != 1 || seen[card.Id] {
			continue
		}
		v := page.Chats[card.Id]
		if card.Id == "" || v == nil || (v.Id != "" && v.Id != card.Id) {
			trace.mark("chat")
			return Inbox{}, ErrPacket
		}
		seen[card.Id] = true
		muted, mutedKnown := conversationMuted(v)
		chat := Chat{Owner: v.Owner, Description: v.Description, Announcement: v.Announcement.GetContent(), AvatarURL: avatarURL(v.MiniAvatar, v.Avatar), ID: card.Id, Name: cmp.Or(v.Name, card.Id), SelfID: c.user.ID, PeerID: conversationPeerID(v, c.user.ID), Type: int(v.Type),
			Members: int(v.Members), Users: int(v.Users), Unread: int(v.Unread), Position: v.Position, HasMessages: v.Latest != "" || v.Position > 0 || v.Unread > 0, Thread: v.Type == 3 || v.Mode == 2 || v.Mode == 3, Muted: muted, MutedKnown: mutedKnown, External: conversationCrossTenant(v)}
		if item := page.Messages[v.Latest]; item != nil {
			m, err := message(item, chat)
			if err != nil || m.ID != v.Latest {
				trace.mark("preview")
				return Inbox{}, ErrPacket
			}
			chat.Last = m
		}
		box.Chats = append(box.Chats, chat)
	}
	trace.mark("complete")
	return box, nil
}

func (c *Client) History(ctx context.Context, chat Chat, token string) (HistoryPage, error) {
	if c.user.ID != chat.SelfID || chat.ID == "" {
		return HistoryPage{}, ErrAccount
	}
	end := chat.Position
	if token != "" {
		n, err := strconv.ParseInt(token, 10, 32)
		if err != nil || n < 0 || n > int64(end) {
			return HistoryPage{}, ErrPacket
		}
		end = int32(n)
	}
	if end < 0 || (end == 0 && !chat.HasMessages && chat.Last.ID == "" && token == "") {
		return HistoryPage{}, nil
	}
	start := max(0, end-49)
	req := &pb.HistoryRequest{Chat: chat.ID}
	for i := end; i >= start; i-- {
		req.Positions = append(req.Positions, i)
	}
	var body pb.History
	if err := c.call(ctx, PullPositions, req, &body); err != nil {
		return HistoryPage{}, err
	}
	var page HistoryPage
	if start > 0 {
		page.Next = strconv.Itoa(int(start - 1))
	}
	for pos, v := range body.Messages {
		if pos < start || pos > end || v == nil || (v.Position != 0 && v.Position != pos) {
			return HistoryPage{}, ErrPacket
		}
		m, err := message(v, chat)
		if err != nil {
			return HistoryPage{}, err
		}
		m.Position = int64(pos)
		page.Messages = append(page.Messages, m)
	}
	slices.SortFunc(page.Messages, func(x, y im.Message) int { return cmp.Compare(x.Position, y.Position) })
	return page, nil
}
