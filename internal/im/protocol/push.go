package protocol

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"compress/zlib"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// ReadPush owns the supplied binary stream until cancellation or disconnect.
// The receiver applies backpressure, so a slow UI cannot cause an unbounded queue.
// It also acknowledges each server id and keeps the WebSocket alive with the
// browser's application-level heartbeat, which the real frontier requires.
func (c *Client) ReadPush(ctx context.Context, ws *websocket.Conn, deliver func([]im.Message) error) error {
	return c.ReadPushEvents(ctx, ws, deliver, nil)
}

// ReadPushEvents reports changed reactions separately. A reaction never
// becomes a message or advances the chat cursor.
func (c *Client) ReadPushEvents(ctx context.Context, ws *websocket.Conn, deliver func([]im.Message) error, changed func([]string) error) error {
	return c.ReadPushUpdates(ctx, ws, deliver, changed, nil)
}

// ReadPushUpdates separates metadata notifications from incoming chat messages.
func (c *Client) ReadPushUpdates(ctx context.Context, ws *websocket.Conn, deliver func([]im.Message) error, changed func([]string) error, readers func(string, string) error) error {
	if c.user.ID == "" {
		return ErrAccount
	}
	if ws == nil {
		return ErrPacket
	}
	ws.MaxPayloadBytes = maxPacket
	const wsWriteTimeout = 10 * time.Second
	abortConn := func() {
		_ = ws.SetDeadline(time.Now().Add(-time.Second))
		_ = ws.Close()
	}
	stop := context.AfterFunc(ctx, abortConn)
	defer stop()
	defer abortConn()
	done := make(chan struct{})
	var writeMu sync.Mutex
	writeErr := make(chan error, 1)
	reportWriteErr := func(err error) {
		if err == nil {
			return
		}
		select {
		case writeErr <- err:
		default:
		}
		abortConn()
	}
	write := func(packet *pb.Packet) error {
		raw, err := encodeFrame(packet, time.Now())
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
		err = websocket.Message.Send(ws, raw)
		_ = ws.SetWriteDeadline(time.Time{})
		return err
	}
	interval := c.heartbeat
	if interval <= 0 {
		interval = 30 * time.Second
	}
	readTimeout := c.readTimeout
	if readTimeout <= 0 {
		readTimeout = max(3*interval, 90*time.Second)
	}
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		lastWall := time.Now().Unix()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				nowWall := time.Now().Unix()
				slept := interval >= time.Second && nowWall-lastWall > int64(interval/time.Second)+15
				lastWall = nowWall
				if err := write(&pb.Packet{Command: 4, PayloadType: 1}); err != nil {
					reportWriteErr(err)
					return
				}
				// After system sleep or App Nap, tighten the read deadline so a
				// half-open socket behind Wi-Fi/NAT/TUN reconnects within 10s.
				if slept {
					_ = ws.SetReadDeadline(time.Now().Add(min(readTimeout, 10*time.Second)))
				}
			}
		}
	}()
	defer func() {
		close(done)
		hbWG.Wait()
	}()
	for {
		_ = ws.SetReadDeadline(time.Now().Add(readTimeout))
		var raw []byte
		err := websocket.Message.Receive(ws, &raw)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			select {
			case wErr := <-writeErr:
				return wErr
			default:
				return err
			}
		}
		// Acknowledge before decoding so a slow or failed decoder does not
		// make the server resend the same frame forever.
		packet, parseErr := parseFrame(raw)
		if parseErr != nil {
			return parseErr
		}
		if packet == nil {
			continue
		}
		if packet.PushId != "" {
			if err := write(&pb.Packet{PushId: packet.PushId, Command: 1, PayloadType: 1, Payload: []byte{0x08, 0x00}}); err != nil {
				reportWriteErr(err)
				return err
			}
		}
		rows, err := c.receivePacket(ctx, packet, changed, readers)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := deliver(rows); err != nil {
				return err
			}
		}
	}
}

// encodeFrame writes the small outgoing frame the browser sends for acks and
// heartbeats. The local protobuf only declares the fields Finch reads, so the
// envelope fields are appended directly.
func encodeFrame(packet *pb.Packet, now time.Time) ([]byte, error) {
	payload, err := proto.Marshal(packet)
	if err != nil {
		return nil, err
	}
	seconds := uint64(now.Unix())
	var frame []byte
	frame = protowire.AppendTag(frame, 1, protowire.VarintType)
	frame = protowire.AppendVarint(frame, seconds)
	frame = protowire.AppendTag(frame, 2, protowire.VarintType)
	frame = protowire.AppendVarint(frame, seconds)
	frame = protowire.AppendTag(frame, 3, protowire.VarintType)
	frame = protowire.AppendVarint(frame, 1)
	frame = protowire.AppendTag(frame, 4, protowire.VarintType)
	frame = protowire.AppendVarint(frame, 1)
	var header []byte
	header = protowire.AppendTag(header, 1, protowire.BytesType)
	header = protowire.AppendString(header, "x-request-time")
	header = protowire.AppendTag(header, 2, protowire.BytesType)
	header = protowire.AppendString(header, strconv.FormatInt(now.UnixMilli(), 10))
	frame = protowire.AppendTag(frame, 5, protowire.BytesType)
	frame = protowire.AppendBytes(frame, header)
	frame = protowire.AppendTag(frame, 7, protowire.BytesType)
	frame = protowire.AppendString(frame, "pb")
	frame = protowire.AppendTag(frame, 8, protowire.BytesType)
	frame = protowire.AppendBytes(frame, payload)
	return frame, nil
}

func frameMeta(raw []byte) (service uint64, payloadType string) {
	walkWireFields(raw, func(num protowire.Number, typ protowire.Type, val []byte) bool {
		if num == 3 && typ == protowire.VarintType {
			if v, n := protowire.ConsumeVarint(val); n >= 0 {
				service = v
			}
		} else if num == 7 && typ == protowire.BytesType {
			if s, n := protowire.ConsumeString(val); n >= 0 {
				payloadType = strings.ToLower(strings.TrimSpace(s))
			}
		}
		return true
	})
	return service, payloadType
}

func packetField11Cmd(raw []byte) int32 {
	var cmd int32
	walkWireFields(raw, func(num protowire.Number, typ protowire.Type, val []byte) bool {
		if num == 11 && typ == protowire.VarintType {
			if v, n := protowire.ConsumeVarint(val); n >= 0 {
				cmd = int32(v)
				return false
			}
		}
		return true
	})
	return cmd
}

func parseFrame(raw []byte) (*pb.Packet, error) {
	var frame pb.Frame
	if len(raw) > maxPacket || decode.Unmarshal(raw, &frame) != nil || len(frame.Payload) == 0 {
		return nil, ErrPacket
	}
	service, payloadType := frameMeta(raw)
	if service != 0 && service != 1 {
		// Ignore non-IM Frontier sideband frames (e.g. docs/calendar/call notices).
		return nil, nil
	}
	if payloadType == "json" {
		return nil, nil
	}
	data := frame.Payload
	encoding := strings.ToLower(frame.Encoding)
	if encoding == "" && bytes.HasPrefix(data, []byte{31, 139}) {
		encoding = "gzip"
	}
	var reader io.ReadCloser
	var err error
	switch encoding {
	case "json":
		return nil, nil
	case "gzip":
		reader, err = gzip.NewReader(bytes.NewReader(data))
	case "zlib", "deflate":
		reader, err = zlib.NewReader(bytes.NewReader(data))
	case "", "identity", "pb":
	default:
		return nil, ErrPacket
	}
	if err != nil {
		return nil, err
	}
	if reader != nil {
		defer reader.Close()
		data, err = io.ReadAll(io.LimitReader(reader, maxPacket+1))
		if err != nil || len(data) > maxPacket {
			return nil, ErrPacket
		}
	}
	if payloadType != "" && payloadType != "pb" && payloadType != "protobuf" {
		return nil, nil
	}
	var p pb.Packet
	if decode.Unmarshal(data, &p) != nil {
		return nil, ErrPacket
	}
	if p.Command == 0 {
		p.Command = packetField11Cmd(data)
	}
	if p.Command == 0 {
		return nil, ErrPacket
	}
	return &p, nil
}

// DecodeFrame handles frames whose complete body is included. Receive also
// resolves references to other packets using the authorized exchange.
func DecodeFrame(raw []byte, self string) ([]im.Message, error) {
	p, e := parseFrame(raw)
	if e != nil || p == nil {
		return nil, e
	}
	return pushRows(p, self)
}

func pushRows(p *pb.Packet, self string) ([]im.Message, error) {
	if p.Command != PushMessages {
		return nil, nil
	}
	var push pb.Push
	if p.Status != 0 || p.PayloadType != 1 || decode.Unmarshal(p.Payload, &push) != nil {
		return nil, ErrPacket
	}
	rows := make([]im.Message, 0, len(push.Messages))
	for key, v := range push.Messages {
		m, err := message(v, Chat{SelfID: self})
		if err != nil {
			return nil, err
		}
		m.Mentioned = push.Mentions[m.ID] || push.Mentions[key]
		rows = append(rows, m)
	}
	sortMessages(rows)
	return rows, nil
}

func sortMessages(rows []im.Message) {
	slices.SortFunc(rows, func(a, b im.Message) int {
		return cmp.Or(cmp.Compare(a.Created, b.Created), cmp.Compare(a.ChatID, b.ChatID), cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID))
	})
}
