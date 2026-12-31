package localapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"testing"
)

func TestSocketBoundary(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "fj-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	handler := func(ctx context.Context, q Request) Reply { return Reply{OK: true, Data: q.Command} }
	l, err := Listen(root, handler)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if sibling, err := Listen(root, handler); err == nil {
		sibling.Close()
		t.Fatal("replaced running listener")
	}
	info, err := os.Stat(socketPath(root))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	for _, req := range []string{`{"command":"send"}`, `{"command":"status","extra":true}`, `{"command":"thread","limit":500}`, `{"command":"search","term":" "}`} {
		c, err := net.Dial("unix", socketPath(root))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(c, req)
		var r Reply
		err = json.NewDecoder(c).Decode(&r)
		c.Close()
		if err != nil || r.OK || r.Code != "invalid_request" {
			t.Fatal(req, r, err)
		}
	}
	if r := Call(root, Request{Command: "status"}); !r.OK {
		t.Fatal(r)
	}
	l.Close()
	if _, err := os.Stat(socketPath(root)); !os.IsNotExist(err) {
		t.Fatal("socket remains", err)
	}
}

func TestWatchStreamAndReplyValidation(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "fjwatch-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)

	l, err := ListenWithStream(root,
		func(ctx context.Context, q Request) Reply {
			if q.Command == "reply" {
				return Reply{OK: true, Data: map[string]any{"chat": q.Chat, "reply_to": q.ReplyTo, "text": q.Text}}
			}
			return Reply{OK: true}
		},
		func(ctx context.Context, q Request, emit func(Event) error) {
			_ = emit(Event{Type: "ready", Mode: "live", GateOpen: true})
			_ = emit(Event{Type: "message", Mode: "live", ChatID: "g1", MsgID: "m1", AtMe: true, Content: "@我 你好"})
			<-ctx.Done()
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	if r := Call(root, Request{Command: "reply", Chat: "g1", ReplyTo: "m1", Text: "收到"}); !r.OK {
		t.Fatalf("expected reply ok, got %+v", r)
	}
	if err := (Request{Command: "reply", Chat: "g1", Text: "   "}).Validate(); err == nil {
		t.Fatal("expected empty reply text to fail validation")
	}
	if err := (Request{Command: "reply", Text: "hi"}).Validate(); err == nil {
		t.Fatal("expected missing chat to fail validation")
	}
	if err := (Request{Command: "react", Chat: "g1", ID: "m1", Emoji: "OnIt"}).Validate(); err != nil {
		t.Fatalf("expected valid react request, got %v", err)
	}
	if err := (Request{Command: "react", Chat: "g1", ID: "m1"}).Validate(); err == nil {
		t.Fatal("expected missing emoji to fail validation")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []Event
	err = Watch(ctx, root, Request{Command: "watch", AtMeOnly: true}, func(ev Event) error {
		got = append(got, ev)
		if len(got) == 2 {
			cancel()
		}
		return nil
	})
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(got) != 2 || got[0].Type != "ready" || !got[0].GateOpen || got[1].MsgID != "m1" || !got[1].AtMe {
		t.Fatalf("unexpected events: %+v", got)
	}
}
