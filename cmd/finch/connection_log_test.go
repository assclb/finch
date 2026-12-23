package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finch/internal/desktop"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
)

func TestConnectionLog(t *testing.T) {
	for _, tc := range []struct{ mode, event, code, hint string }{
		{"http", "stage=http_response result=http", "http=503", "HTTP 503"},
		{"status", "stage=im_status result=im_status", "http=200 im=47", "IM 47"},
		{"bad", "stage=envelope_decode result=invalid_data", "http=200", "响应包无法解析"},
		{"size", "stage=envelope_size result=invalid_data", "http=200", "超出大小限制"},
		{"empty", "stage=envelope_empty result=invalid_data", "http=200", "响应为空"},
		{"cmd", "stage=envelope_command result=invalid_data", "http=200 im=0 expected=1000 received=1001 alternate=1000 format=1", "响应类型与请求不符"},
		{"format", "stage=envelope_format result=invalid_data", "http=200", "不支持的响应格式"},
		{"id", "stage=envelope_id result=invalid_data", "http=200", "响应与请求不匹配"},
		{"errorFormat", "stage=envelope_format result=im_status", "http=200 im=47", "IM 47"},
		{"decode", "stage=payload result=decode", "http=200", "无法解析会话列表"},
		{"missing", "stage=chat result=invalid_data", "http=200", "数据格式异常"},
		{"folder", "folder=true stage=request result=timeout", "http=0", "请求超时"},
		{"account", "stage=http_response result=account", "http=403", "账号状态异常"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			s := &shell{root: t.TempDir()}
			db, err := storage.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			calls := 0
			c := protocol.New(protocol.Account{ID: "private-user"}, func(ctx context.Context, raw []byte) ([]byte, error) {
				calls++
				if calls > 1 {
					return nil, context.DeadlineExceeded
				}
				var p pb.Packet
				if err := proto.Unmarshal(raw, &p); err != nil {
					return nil, err
				}
				protocol.RecordFeedHTTPStatus(ctx, 200)
				switch tc.mode {
				case "http":
					protocol.RecordFeedHTTPStatus(ctx, 503)
					return nil, errors.New("private-url private-response")
				case "account":
					protocol.RecordFeedHTTPStatus(ctx, 403)
					return nil, errors.Join(protocol.ErrAccount, errors.New("private-identity"))
				case "status":
					p.Status = 47
				case "size":
					return make([]byte, 8<<20+1), nil
				case "empty":
					return nil, nil
				case "cmd":
					p.Command++
					protocol.RecordFeedCommand11(ctx, 1000)
				case "id":
					p.Cid = "private-unknown"
				case "format":
					p.PayloadType = 2
				case "errorFormat":
					p.PayloadType = 2
					p.Status = 47
				case "bad":
					return []byte("\x00private-raw"), nil
				case "decode":
					p.Payload = []byte{0xff}
				case "missing", "folder":
					entry := &pb.Entry{Id: "private-chat", Type: 1}
					if tc.mode == "folder" {
						entry.Id = "12"
						entry.Type = 5
					}
					payload, e := proto.Marshal(&pb.Feed{Cards: []*pb.Entry{entry}})
					if e != nil {
						return nil, e
					}
					p.Payload = payload
				}
				return proto.Marshal(&p)
			})
			a := desktop.NewConnected(t.Context(), db, c)
			a.ReportInbox = s.logInbox
			tt := ui.NewTester(a.View, 730, 520)
			until := time.Now().Add(3 * time.Second)
			for !tt.HasText("连接异常") && time.Now().Before(until) {
				tt.Frame()
				time.Sleep(time.Millisecond)
			}
			data, err := os.ReadFile(filepath.Join(s.root, "connection.log"))
			if err != nil {
				t.Fatal(err)
			}
			row := string(data)
			if !tt.HasText(tc.hint) || tt.HasText("private-") || strings.Contains(row, "private-") || !strings.Contains(row, tc.event) || !strings.Contains(row, tc.code) || !strings.Contains(row, "elapsed_ms=") || strings.Count(row, "\n") != 1 {
				t.Fatal("unexpected diagnostic", row)
			}
			t.Log(strings.TrimSpace(row))
		})
	}
}

func TestConnectionLogRotation(t *testing.T) {
	s := &shell{root: t.TempDir()}
	path := filepath.Join(s.root, "connection.log")
	for range 2 {
		if err := os.WriteFile(path, make([]byte, maxConnectionLog), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.logInbox(desktop.InboxReport{}); err != nil {
			t.Fatal(err)
		}
		current, err := os.Stat(path)
		if err != nil || current.Size() >= maxConnectionLog || current.Mode().Perm() != 0600 {
			t.Fatal("current log", err)
		}
		old, err := os.Stat(path + ".1")
		if err != nil || old.Size() != maxConnectionLog {
			t.Fatal("previous log", err)
		}
	}
}
