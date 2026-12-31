package localapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const timeout = 5 * time.Second

func socketPath(root string) string { return filepath.Join(root, "cli.sock") }

func Call(root string, q Request) Reply {
	conn, err := net.DialTimeout("unix", socketPath(root), time.Second)
	if err != nil {
		return Fail("unavailable", "请先打开支持 CLI 的飞简客户端")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout + time.Second))
	if json.NewEncoder(conn).Encode(q) != nil {
		return Fail("disconnected", "请求未送达飞简")
	}
	var r Reply
	dec := json.NewDecoder(conn)
	dec.UseNumber()
	if dec.Decode(&r) != nil {
		return Fail("disconnected", "飞简未返回有效结果，请稍后重试")
	}
	return r
}

// Watch subscribes to the local desktop event stream until ctx is canceled or
// the connection closes.
func Watch(ctx context.Context, root string, q Request, onEvent func(Event) error) error {
	q.Command = "watch"
	if err := q.Validate(); err != nil {
		return err
	}
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(ctx, "unix", socketPath(root))
	if err != nil {
		return errors.New("unavailable: 请先打开支持 CLI 的飞简客户端")
	}
	defer conn.Close()
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	conn.SetWriteDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(q); err != nil {
		return err
	}
	conn.SetDeadline(time.Time{})
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		if ev.Type == "" {
			var rep Reply
			if json.Unmarshal(line, &rep) == nil && rep.Code != "" {
				return errors.New(rep.Code + ": " + rep.Error)
			}
			continue
		}
		if err := onEvent(ev); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.EOF
}

type Handler func(context.Context, Request) Reply

type StreamHandler func(context.Context, Request, func(Event) error)

func Listen(root string, handler Handler) (net.Listener, error) {
	return ListenWithStream(root, handler, nil)
}

func ListenWithStream(root string, handler Handler, stream StreamHandler) (net.Listener, error) {
	path := socketPath(root)
	l, err := net.Listen("unix", path)
	// Only replace a stale socket. Never unlink another running app's listener.
	if errors.Is(err, syscall.EADDRINUSE) {
		if info, e := os.Lstat(path); e == nil && info.Mode()&os.ModeSocket != 0 {
			conn, e := net.DialTimeout("unix", path, 200*time.Millisecond)
			if conn != nil {
				conn.Close()
			}
			if errors.Is(e, syscall.ECONNREFUSED) && os.Remove(path) == nil {
				l, err = net.Listen("unix", path)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		l.Close()
		return nil, err
	}
	go func() {
		// Bound short RPC work and long-lived watch streams independently.
		slots := make(chan struct{}, 4)
		watchSlots := make(chan struct{}, 8)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go dispatchConn(conn, slots, watchSlots, handler, stream)
		}
	}()
	return l, nil
}

func dispatchConn(conn net.Conn, slots, watchSlots chan struct{}, handler Handler, stream StreamHandler) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout + 200*time.Millisecond))
	var q Request
	dec := json.NewDecoder(io.LimitReader(conn, 16384))
	dec.DisallowUnknownFields()
	enc := json.NewEncoder(conn)
	enc.SetEscapeHTML(false)
	if dec.Decode(&q) != nil {
		enc.Encode(Fail("invalid_request", "请求格式无效"))
		return
	}
	if err := q.Validate(); err != nil {
		enc.Encode(Fail("invalid_request", err.Error()))
		return
	}
	if q.Command == "watch" {
		if stream == nil {
			enc.Encode(Fail("unsupported", "当前飞简实例不支持事件订阅"))
			return
		}
		select {
		case watchSlots <- struct{}{}:
			defer func() { <-watchSlots }()
		default:
			conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
			enc.Encode(Fail("busy", "事件订阅连接数已达上限"))
			return
		}
		conn.SetDeadline(time.Time{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// Detect peer disconnect promptly without blocking writes.
		go func() {
			var b [1]byte
			_, _ = conn.Read(b[:])
			cancel()
		}()
		stream(ctx, q, func(ev Event) error {
			conn.SetWriteDeadline(time.Now().Add(timeout))
			return enc.Encode(ev)
		})
		return
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		enc.Encode(Fail("busy", "查询繁忙，请稍后重试"))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if q.Limit == 0 {
		q.Limit = 20
	}
	enc.Encode(handler(ctx, q))
}
