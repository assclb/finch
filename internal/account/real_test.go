package account

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRealQRInit is the only test that talks to Feishu. It stops after
// receiving the QR token, so it needs no account and leaves no session.
// Run it explicitly: FINCH_REAL_LOGIN=1 go test -run TestRealQRInit ./internal/account
func TestRealQRInit(t *testing.T) {
	if os.Getenv("FINCH_REAL_LOGIN") != "1" {
		t.Skip("set FINCH_REAL_LOGIN=1 to probe the real Feishu login endpoint")
	}
	login, err := NewLogin(Feishu)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = login.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if len(login.QR()) == 0 {
		t.Fatal("empty QR image")
	}
	if login.flowKey == "" || login.token == "" {
		t.Fatalf("flow=%q token=%q", login.flowKey, login.token)
	}
}
