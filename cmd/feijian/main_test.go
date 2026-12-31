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
		{[]string{"snapshot", "--limit", "10"}, `"command":"snapshot"`},
		{[]string{"people", "林青", "--limit", "5"}, `"term":"林青"`},
		{[]string{"people", "--limit", "5"}, `"command":"people"`},
		{[]string{"messages", "--chat", "9999999999999999999", "--limit", "12"}, "9999999999999999999"},
		{[]string{"search", "有空吗", "--limit", "5"}, "有空吗"},
		{[]string{"thread", "reply", "--chat", "conversation"}, "reply"},
		{[]string{"inspect", "--chat", "chat", "m1"}, "m1"},
		{[]string{"chats", "--unread"}, `"unread":true`},
		{[]string{"reply", "--chat", "chat-1", "--reply", "m1", "--text", "收到"}, `"command":"reply"`},
		{[]string{"react", "--chat", "chat-1", "--id", "m1", "--emoji", "OnIt"}, `"command":"react"`},
	} {
		out.Reset()
		if code := run(tc.args, &out); code != 0 || !json.Valid(out.Bytes()) || !bytes.Contains(out.Bytes(), []byte(tc.want)) {
			t.Fatal(tc.args, code, out.String())
		}
	}
	for _, args := range [][]string{
		{"send", "hello"},
		{"reply", "--text", "缺少群ID"},
		{"reply", "--chat", "c1"},
		{"react", "--chat", "c1", "--id", "m1"},
		{"watch", "--limit", "10"},
		{"search"},
		{"messages", "--limit", "101"},
		{"chats", "--limit", "0"},
		{"context", "--unread"},
		{"inspect"},
		{"messages", "--cursor", "bad"},
		{"search", "a", "b"},
		{"snapshot", "--cursor", "1"},
		{"docs"},
		{"docs", "delete"},
		{"docs", "search", "--type", "invalid"},
		{"docs", "search", "--limit", "51"},
		{"wiki"},
		{"wiki", "tree"},
	} {
		out.Reset()
		if code := run(args, &out); code != 2 || !json.Valid(out.Bytes()) {
			t.Fatal(args, code, out.String())
		}
	}
}

func TestResolveOwner(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "fjown-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	root := filepath.Join(home, "Finch")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}

	if uid, fail := resolveOwnerWith(context.Background(), root, "7238538523451162628", "me", nil); fail != nil || uid != "7238538523451162628" {
		t.Fatalf("expected self uid, got %q %+v", uid, fail)
	}
	if uid, fail := resolveOwnerWith(context.Background(), root, "7238538523451162628", "7550502129855447043", nil); fail != nil || uid != "7550502129855447043" {
		t.Fatalf("expected raw uid, got %q %+v", uid, fail)
	}
	// Cloud fallback works even when Finch desktop socket is unavailable.
	cloudStub := func(_ context.Context, name string) ([]personCandidate, error) {
		if name == "黄加胜" {
			return []personCandidate{{UserID: "6969616141052346396", Name: "黄加胜"}}, nil
		}
		return nil, nil
	}
	if uid, fail := resolveOwnerWith(context.Background(), root, "100", "黄加胜", cloudStub); fail != nil || uid != "6969616141052346396" {
		t.Fatalf("expected cloud fallback uid, got %q %+v", uid, fail)
	}

	l, err := localapi.Listen(root, func(ctx context.Context, q localapi.Request) localapi.Reply {
		if q.Command == "people" && q.Term == "陈" {
			return localapi.Reply{OK: true, Data: []personCandidate{
				{UserID: "101", Name: "陈伟佳"},
				{UserID: "102", Name: "陈长顺"},
			}}
		}
		if q.Command == "people" && q.Term == "陈伟佳" {
			return localapi.Reply{OK: true, Data: []personCandidate{
				{UserID: "101", Name: "陈伟佳"},
			}}
		}
		return localapi.Reply{OK: true, Data: []personCandidate{}}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	if uid, fail := resolveOwnerWith(context.Background(), root, "100", "陈伟佳", nil); fail != nil || uid != "101" {
		t.Fatalf("expected 陈伟佳 -> 101, got %q %+v", uid, fail)
	}
	if _, fail := resolveOwnerWith(context.Background(), root, "100", "陈", nil); fail == nil || fail.Code != "ambiguous_owner" {
		t.Fatalf("expected ambiguous_owner, got %+v", fail)
	}
	if _, fail := resolveOwnerWith(context.Background(), root, "100", "不存在", nil); fail == nil || fail.Code != "owner_not_found" {
		t.Fatalf("expected owner_not_found, got %+v", fail)
	}
}
