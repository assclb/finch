package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"finch/internal/localapi"
)

func TestCLI(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "fjcli-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "Finch")
	if err = os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run([]string{"status"}, &out); code != 1 || !bytes.Contains(out.Bytes(), []byte("unavailable")) {
		t.Fatal(code, out.String())
	}
	l, err := localapi.Listen(root, func(ctx context.Context, q localapi.Request) localapi.Reply {
		return localapi.Reply{OK: true, Data: q}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"status"}, "status"},
		{[]string{"context"}, "context"},
		{[]string{"messages", "--chat", "9999999999999999999", "--limit", "12"}, "9999999999999999999"},
		{[]string{"search", "有空吗", "--limit", "5"}, "有空吗"},
		{[]string{"thread", "reply", "--chat", "conversation"}, "reply"},
		{[]string{"inspect", "--chat", "chat", "m1"}, "m1"},
		{[]string{"chats", "--unread"}, `"unread":true`},
	} {
		out.Reset()
		if code := run(tc.args, &out); code != 0 || !json.Valid(out.Bytes()) || !bytes.Contains(out.Bytes(), []byte(tc.want)) {
			t.Fatal(tc.args, code, out.String())
		}
	}
	for _, args := range [][]string{{"send", "hello"}, {"search"}, {"messages", "--limit", "101"}, {"chats", "--limit", "0"}, {"context", "--unread"}, {"inspect"}, {"messages", "--cursor", "bad"}, {"search", "a", "b"}} {
		out.Reset()
		if code := run(args, &out); code != 2 || !json.Valid(out.Bytes()) {
			t.Fatal(args, code, out.String())
		}
	}
}
