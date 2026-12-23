package protocol

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestEmojiResourcesProtocolAndDownload(t *testing.T) {
	const emojiKey = "7308665723713552388"
	const imgKey = "v3_005q_47294482-9d53-474c-8566-2332b17180cg"

	// Build a realistic PullEmojiResourcesByEmojiKeysResponse matching live wire format.
	var fileInfo []byte
	fileInfo = appendWireString(fileInfo, 1, imgKey)
	fileInfo = appendWireString(fileInfo, 2, "eu_nc-cdn")

	var defaultImg []byte
	defaultImg = appendWireString(defaultImg, 1, imgKey)
	defaultImg = appendWireVarint(defaultImg, 3, 170)
	defaultImg = appendWireVarint(defaultImg, 4, 32)
	defaultImg = appendWireBytes(defaultImg, 5, fileInfo)

	var i18nImages []byte
	i18nImages = appendWireBytes(i18nImages, 1, defaultImg)

	var zhKV []byte
	zhKV = appendWireString(zhKV, 1, "zh-CN")
	zhKV = appendWireString(zhKV, 2, "还得是你！")

	var i18nText []byte
	i18nText = appendWireString(i18nText, 1, "Fallback")
	i18nText = appendWireBytes(i18nText, 2, zhKV)

	var resourceItem []byte
	resourceItem = appendWireString(resourceItem, 1, emojiKey)
	resourceItem = appendWireBytes(resourceItem, 2, i18nText)
	resourceItem = appendWireString(resourceItem, 3, imgKey)
	resourceItem = appendWireBytes(resourceItem, 6, i18nImages)

	var resourceSet []byte
	resourceSet = appendWireVarint(resourceSet, 2, 3) // OTHER_TENANT_CUSTOM
	resourceSet = appendWireBytes(resourceSet, 3, resourceItem)

	var respPayload []byte
	respPayload = appendWireBytes(respPayload, 1, resourceSet)

	var gotKeys []string
	var gotAccess uint64
	c := New(Account{ID: "me"}, func(ctx context.Context, data []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		if p.Command != PullEmojiResourcesByKeys {
			t.Fatalf("unexpected cmd %d", p.Command)
		}
		b := p.Payload
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				t.Fatal("bad request tag")
			}
			b = b[n:]
			switch {
			case num == 1 && typ == protowire.BytesType:
				s, m := protowire.ConsumeString(b)
				if m < 0 {
					t.Fatal("bad key")
				}
				gotKeys = append(gotKeys, s)
				b = b[m:]
			case num == 3 && typ == protowire.VarintType:
				v, m := protowire.ConsumeVarint(b)
				if m < 0 {
					t.Fatal("bad accessType")
				}
				gotAccess = v
				b = b[m:]
			default:
				t.Fatalf("unexpected field %d/%d", num, typ)
			}
		}
		p.Command = ackCommand
		p.Payload = respPayload
		return proto.Marshal(&p)
	})

	got, err := c.EmojiResources(t.Context(), []string{emojiKey, emojiKey, " "})
	if err != nil {
		t.Fatalf("EmojiResources failed: %v", err)
	}
	if len(gotKeys) != 1 || gotKeys[0] != emojiKey || gotAccess != 1 {
		t.Fatalf("unexpected request keys=%v access=%d", gotKeys, gotAccess)
	}
	res, ok := got[emojiKey]
	if !ok {
		t.Fatalf("missing resolved key %s in %+v", emojiKey, got)
	}
	if res.Text != "还得是你！" || res.ImageKey != imgKey || res.Width != 170 || res.Height != 32 || !res.UseFileAPI || res.Deleted {
		t.Fatalf("unexpected resource: %+v", res)
	}

	var requestedPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.Path
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("fake-png-bytes"))
	}))
	defer srv.Close()

	media, err := c.WithMedia(srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := media.DownloadEmojiResource(t.Context(), res)
	if err != nil {
		t.Fatalf("DownloadEmojiResource failed: %v", err)
	}
	if requestedPath != "/static-resource/v1/"+imgKey || string(raw) != "fake-png-bytes" {
		t.Fatalf("unexpected download path=%q len=%d", requestedPath, len(raw))
	}
	if _, err := media.DownloadEmojiResource(t.Context(), EmojiResource{ImageKey: "../escape"}); err == nil {
		t.Fatal("expected invalid ImageKey to be rejected")
	}
}
