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
