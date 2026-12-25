package account

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func testRegion(server string) Region {
	ws := "ws" + strings.TrimPrefix(server, "http")
	return Region{Name: "test", Label: "Test", AccountsBase: server, LoginBase: server, APIBase: server,
		WebOrigin: server, WSBase: ws + "/ws/v2", FileBase: server, WebAppID: "161471", Locale: "zh_CN"}
}

func TestLoginFlow(t *testing.T) {
	step := 0
	var flowSeen, cookieSeen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts/qrlogin/init":
			if r.Header.Get("X-App-Id") != "1" || r.Header.Get("X-Terminal-Type") != "2" {
				t.Errorf("missing QR headers: %v", r.Header)
			}
			http.SetCookie(w, &http.Cookie{Name: "passport_web_did", Value: "did-1", Path: "/"})
			w.Header().Set("X-Flow-Key", "flow-1")
			io.WriteString(w, `{"code":0,"message":"ok","data":{"next_step":"qr_login_polling","step_info":{"status":0,"token":"token-1"}}}`)
		case "/accounts/qrlogin/polling":
			flowSeen = r.Header.Get("X-Flow-Key")
			cookieSeen = r.Header.Get("Cookie")
			step++
			if step == 1 {
				io.WriteString(w, `{"code":0,"data":{"next_step":"qr_login_polling","step_info":{"status":2}}}`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "session-1", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "swp_csrf_token", Value: "csrf-1", Path: "/"})
			io.WriteString(w, `{"code":0,"data":{"next_step":"login_success","step_info":{"status":0}}}`)
		case "/suite/passport/frontier_ticket/":
			if !strings.Contains(r.Header.Get("Cookie"), "session=session-1") {
				t.Errorf("ticket missing session cookie: %q", r.Header.Get("Cookie"))
			}
			io.WriteString(w, `{"ticket":"ticket-1"}`)
		case "/accounts/web/user":
			if r.Header.Get("x-app-id") != "12" || r.Header.Get("x-csrf-token") != "csrf-1" {
				t.Errorf("missing user headers: %v", r.Header)
			}
			io.WriteString(w, `{"data":{"user":{"id":7351234567890123456,"name":"张三","avatar_url":"https://example.invalid/a.png"}}}`)
		case "/messenger/":
			io.WriteString(w, `<script>window.meta={appKey: "key-1", teaAppId: "161471"}</script>`)
		case "/next/messenger":
			http.SetCookie(w, &http.Cookie{Name: "tenant", Value: "tenant-1", Path: "/"})
			io.WriteString(w, "ok")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	region := testRegion(server.URL)
	login, err := NewLogin(region)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err = login.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if len(login.QR()) == 0 || !strings.HasPrefix(string(login.QR()), "\x89PNG") {
		t.Fatal("QR image is not PNG")
	}
	first, err := login.Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Scanned() || first.LoggedIn {
		t.Fatalf("first poll = %+v", first)
	}
	second, err := login.Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !second.LoggedIn {
		t.Fatalf("second poll = %+v", second)
	}
	if flowSeen != "flow-1" || !strings.Contains(cookieSeen, "passport_web_did=did-1") {
		t.Fatalf("flow or cookie lost: %q %q", flowSeen, cookieSeen)
	}
	creds, err := login.Finish(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if creds.UserID != "7351234567890123456" || creds.UserName != "张三" || creds.AppKey != "key-1" || creds.DeviceID != "did-1" || creds.CSRF != "csrf-1" || creds.Cookies["tenant"] != "tenant-1" {
		t.Fatalf("credentials = %+v", creds)
	}
	dir := t.TempDir()
	if err = creds.Save(dir); err != nil {
		t.Fatal(err)
	}
	back, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if back.UserID != creds.UserID || back.Cookies["session"] != "session-1" {
		t.Fatalf("round trip = %+v", back)
	}
	ok, err := Check(ctx, region, back)
	if err != nil || !ok {
		t.Fatalf("check = %v %v", ok, err)
	}
}

func TestExchangeHeadersAndReceipt(t *testing.T) {
	var command, appID, cookie, origin, requestID, locale, lgwLocale string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/im/gateway/" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var request pb.Packet
		if err := proto.Unmarshal(raw, &request); err != nil {
			t.Errorf("request packet: %v", err)
		}
		command, appID, cookie = r.Header.Get("x-command"), r.Header.Get("x-appid"), r.Header.Get("Cookie")
		origin, requestID = r.Header.Get("Origin"), r.Header.Get("x-request-id")
		locale, lgwLocale = r.Header.Get("locale"), r.Header.Get("x-lgw-locale")
		payload, _ := proto.Marshal(&pb.Feed{})
		receipt, _ := proto.Marshal(&pb.Packet{Cid: "", Command: 1000, PayloadType: 1, Payload: payload})
		w.Write(receipt)
	}))
	defer server.Close()

	region := testRegion(server.URL)
	creds := &Credentials{Region: "test", Cookies: map[string]string{"session": "s1"}, DeviceID: "d1", AppKey: "k1", UserID: "42", WebAppID: "161471"}
	session, err := Open(region, creds)
	if err != nil {
		t.Fatal(err)
	}
	box, err := session.Client.List(t.Context(), "42", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(box.Chats) != 0 {
		t.Fatalf("chats = %d", len(box.Chats))
	}
	if command != "1000" || appID != "161471" || !strings.Contains(cookie, "session=s1") || origin != region.WebOrigin || len(requestID) != 36 || locale != "zh_CN" || lgwLocale != "zh_CN" {
		t.Fatalf("headers: command=%q appid=%q cookie=%q origin=%q request=%q locale=%q lgwLocale=%q", command, appID, cookie, origin, requestID, locale, lgwLocale)
	}
}

func TestStreamURL(t *testing.T) {
	creds := &Credentials{UserID: "42", DeviceID: "device-1", AppKey: "key-1", WebAppID: "161471", Cookies: map[string]string{"session": "s"}}
	session, err := Open(testRegion("https://example.invalid"), creds)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := session.streamURL("ticket-1")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	sum := md5.Sum([]byte("2key-1device-1f8a69f1719916z"))
	if q.Get("access_key") != hex.EncodeToString(sum[:]) || q.Get("device_id") != "device-1" || q.Get("ticket") != "ticket-1" || q.Get("type") != "sdk_main" {
		t.Fatalf("query = %v", q)
	}
}

func TestReadReceiptRejectsConflict(t *testing.T) {
	request := &pb.Packet{Command: 1000, Cid: "request"}
	for _, tc := range []struct {
		cid string
		alt uint64
		ok  bool
	}{
		{"request", 1000, true}, {"", 0, true}, {"other", 1000, false}, {"request", 43, false},
	} {
		raw, err := proto.Marshal(&pb.Packet{Command: 1, Cid: tc.cid, PayloadType: 1})
		if err != nil {
			t.Fatal(err)
		}
		if tc.alt != 0 {
			raw = protowire.AppendTag(raw, 11, protowire.VarintType)
			raw = protowire.AppendVarint(raw, tc.alt)
		}
		_, err = normalizeReceipt(raw, request)
		if (err == nil) != tc.ok {
			t.Fatalf("receipt %+v: %v", tc, err)
		}
	}
}

func TestNormalizeReceiptReadsCommand11(t *testing.T) {
	payload, _ := proto.Marshal(&pb.Feed{})
	var raw []byte
	raw = protowire.AppendTag(raw, 2, protowire.VarintType)
	raw = protowire.AppendVarint(raw, 1)
	raw = protowire.AppendTag(raw, 11, protowire.VarintType)
	raw = protowire.AppendVarint(raw, 1000)
	raw = protowire.AppendTag(raw, 5, protowire.BytesType)
	raw = protowire.AppendBytes(raw, payload)
	request := &pb.Packet{Cid: "cid-1", Command: 1000}
	normalized, err := normalizeReceipt(raw, request)
	if err != nil {
		t.Fatal(err)
	}
	var receipt pb.Packet
	if err = proto.Unmarshal(normalized, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Cid != "cid-1" || receipt.Command != 1000 || receipt.PayloadType != 1 {
		t.Fatalf("receipt cid=%q command=%d type=%d", receipt.Cid, receipt.Command, receipt.PayloadType)
	}
}

func TestCookieHeaderStable(t *testing.T) {
	got := cookieHeader(map[string]string{"b": "2", "a": "1"})
	if got != "a=1; b=2" {
		t.Fatalf("cookie = %q", got)
	}
	if _, err := json.Marshal(QRStep{}); err != nil {
		t.Fatal(err)
	}
}

func TestCookieHostAllowsTenantSubdomains(t *testing.T) {
	transport := newCookieTransport(Feishu, map[string]string{"session": "s"})
	for _, host := range []string{"accounts.feishu.cn", "open-dev.feishu.cn", "fzzz.feishu.cn", "internal-api-lark-api.feishu.cn"} {
		if !transport.cookieHost(host) {
			t.Errorf("%s should receive the session", host)
		}
	}
	for _, host := range []string{"evil.com", "feishu.cn.evil.com", "notfeishu.cn"} {
		if transport.cookieHost(host) {
			t.Errorf("%s must not receive the session", host)
		}
	}
}

func TestCookiesSurviveRedirects(t *testing.T) {
	var finalCookie string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		finalCookie = r.Header.Get("Cookie")
		io.WriteString(w, "ok")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/messenger/", http.StatusFound)
	}))
	defer source.Close()
	region := testRegion(source.URL)
	region.APIBase = target.URL
	client := newAuthedClient(region, map[string]string{"session": "s1"}, 5*time.Second)
	res, err := client.Get(source.URL + "/messenger/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if !strings.Contains(finalCookie, "session=s1") {
		t.Fatalf("redirect lost cookie: %q", finalCookie)
	}
}

func TestSeededJarReachesTenantHost(t *testing.T) {
	jar := seededJar(Feishu, map[string]string{"session": "s1"})
	cookies := jar.Cookies(&url.URL{Scheme: "https", Host: "fzzz.feishu.cn"})
	found := false
	for _, cookie := range cookies {
		found = found || cookie.Name == "session" && cookie.Value == "s1"
	}
	if !found {
		t.Fatalf("tenant host cookies = %v", cookies)
	}
	if other := jar.Cookies(&url.URL{Scheme: "https", Host: "evil.example"}); len(other) != 0 {
		t.Fatalf("unrelated host cookies = %v", other)
	}
}

func TestAppKeyFailureKeepsSessionForRetry(t *testing.T) {
	serveMessenger := false
	step := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts/qrlogin/init":
			w.Header().Set("X-Flow-Key", "flow")
			http.SetCookie(w, &http.Cookie{Name: "passport_web_did", Value: "did", Path: "/"})
			io.WriteString(w, `{"code":0,"data":{"step_info":{"token":"token"}}}`)
		case "/accounts/qrlogin/polling":
			step++
			if step == 1 {
				io.WriteString(w, `{"code":0,"data":{"next_step":"qr_login_polling","step_info":{"status":1}}}`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "session", Path: "/"})
			io.WriteString(w, `{"code":0,"data":{"next_step":"login_success","step_info":{"status":0}}}`)
		case "/suite/passport/frontier_ticket/":
			io.WriteString(w, `{"ticket":"ticket"}`)
		case "/accounts/web/user":
			io.WriteString(w, `{"data":{"user":{"id":42,"name":"测试"}}}`)
		case "/messenger/":
			if !serveMessenger {
				http.Error(w, "not ready", http.StatusInternalServerError)
				return
			}
			io.WriteString(w, `<script>appKey: "key-after-retry"</script>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	region := testRegion(server.URL)
	login, err := NewLogin(region)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err = login.Init(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = login.Poll(ctx)
	if _, err = login.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	creds, err := login.Finish(ctx)
	if creds == nil || !errors.Is(err, ErrAppKey) {
		t.Fatalf("finish = %+v %v", creds, err)
	}
	if creds.UserID != "42" || creds.AppKey != "" {
		t.Fatalf("credentials = %+v", creds)
	}
	serveMessenger = true
	if err = creds.Reload(ctx, region); err != nil {
		t.Fatal(err)
	}
	if creds.AppKey != "key-after-retry" {
		t.Fatalf("app key = %q", creds.AppKey)
	}
}

func TestTenantIndexURLFromLoginRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/messenger/" {
			http.Redirect(w, r, "/accounts/page/login?redirect_uri=https%3A%2F%2Ftenant.feishu.cn%2Fmessenger%2F", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	region := testRegion(server.URL)
	client := newAuthedClient(region, map[string]string{"session": "s"}, 5*time.Second)
	if got := tenantIndexURL(t.Context(), client, region); got != "https://tenant.feishu.cn/messenger/index.html" {
		t.Fatalf("tenant index = %q", got)
	}
}

func TestKeepaliveMergesCookies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts/csrf":
			http.SetCookie(w, &http.Cookie{Name: "swp_csrf_token", Value: "new-csrf", Path: "/"})
			w.WriteHeader(http.StatusOK)
		case "/suite/passport/frontier_ticket/":
			io.WriteString(w, `{"ticket":"t"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	creds := &Credentials{Region: "test", Cookies: map[string]string{"session": "s", "swp_csrf_token": "old"}, DeviceID: "d", AppKey: "k", UserID: "42"}
	session, err := Open(testRegion(server.URL), creds)
	if err != nil {
		t.Fatal(err)
	}
	if err = session.Keepalive(t.Context()); err != nil {
		t.Fatal(err)
	}
	if creds.CSRF != "new-csrf" || creds.Cookies["swp_csrf_token"] != "new-csrf" {
		t.Fatalf("csrf = %q cookies = %v", creds.CSRF, creds.Cookies)
	}
}

func TestMatchAppKeyShapes(t *testing.T) {
	for _, raw := range []string{
		`<script>window.__feishuMeta={"appKey":"key-1"}</script>`,
		`<script>appKey: "key-1"</script>`,
		`<script>appKey:'key-1'</script>`,
	} {
		if got := matchAppKey([]byte(raw)); got != "key-1" {
			t.Errorf("%s -> %q", raw, got)
		}
	}
	if got := matchAppKey([]byte(`<p>no key</p>`)); got != "" {
		t.Errorf("unexpected %q", got)
	}
}

func TestWriteAckRejectsConflicts(t *testing.T) {
	for _, op := range []int32{protocol.PutReaction, protocol.DeleteReaction, protocol.PutMessage} {
		req := &pb.Packet{Command: op, Cid: "request"}
		for _, tc := range []struct {
			cid    string
			alt    int32
			accept bool
		}{
			{"request", op, true}, {"", 0, true}, {"other", op, false}, {"request", protocol.PullFeed, false},
		} {
			raw, _ := proto.Marshal(&pb.Packet{Command: 1, Cid: tc.cid, PayloadType: 1})
			if tc.alt != 0 {
				raw = protowire.AppendVarint(protowire.AppendTag(raw, 11, protowire.VarintType), uint64(tc.alt))
			}
			if _, err := normalizeReceipt(raw, req); (err == nil) != tc.accept {
				t.Fatal(op, tc, err)
			}
		}
	}
}
