package localapi

import (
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

type Handler func(context.Context, Request) Reply

func Listen(root string, handler Handler) (net.Listener, error) {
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
		// Bound outstanding work independently of the number of CLI invocations.
		slots := make(chan struct{}, 4)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				go func() {
					defer func() { <-slots }()
					serve(conn, handler)
				}()
			default:
				conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
				json.NewEncoder(conn).Encode(Fail("busy", "查询繁忙，请稍后重试"))
				conn.Close()
			}
		}
	}()
	return l, nil
}

func serve(conn net.Conn, handler Handler) {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline.Add(200 * time.Millisecond))
	var q Request
	dec := json.NewDecoder(io.LimitReader(conn, 8192))
	dec.DisallowUnknownFields()
	enc := json.NewEncoder(conn)
	if dec.Decode(&q) != nil {
		enc.Encode(Fail("invalid_request", "请求格式无效"))
		return
	}
	if err := q.Validate(); err != nil {
		enc.Encode(Fail("invalid_request", err.Error()))
		return
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	enc.Encode(handler(ctx, q))
}
