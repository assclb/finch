package protocol

import (
	"context"
	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRichEmotionAndSticker(t *testing.T) {
	r := &pb.Rich{Roots: []string{"1"}, Elements: &pb.Elements{Nodes: map[string]*pb.Element{"1": {Tag: 10, Property: pack(t, &pb.TextValue{Text: "Lark_Emoji_Glance_0"})}}}}
	body, runs := displayBody(4, pack(t, &pb.Text{Text: "[表情]", Rich: r}))
	if body != "🐺" || len(runs) != 1 || runs[0].Emotion != "Lark_Emoji_Glance_0" || runs[0].End != len(body) {
		t.Error("emotion rendered as", body)
	}
	raw := protowire.AppendString(protowire.AppendTag(nil, 4, 2), "sticker_image")
	if a := attachment(10, raw); a == nil || !a.Image || a.Key != "sticker_image" {
		t.Error("sticker has no image", a)
	}
}

func TestStickerAndReactionsProtocol(t *testing.T) {
	c := New(Account{ID: "me", CanSend: true}, func(ctx context.Context, data []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		switch p.Command {
		case PullReactions:
			var req pb.ReactionQuery
			if proto.Unmarshal(p.Payload, &req) != nil || len(req.Ids) != 1 || req.Ids[0] != "m" || !req.Chatters {
				t.Fatal("invalid reaction query")
			}
			p.Command = 1
			p.Payload = pack(t, &pb.ReactionList{Messages: []*pb.MessageReactions{
				{Id: "m", Groups: []*pb.ReactionGroup{{Type: "BLACKFACE", Count: 1, Chatters: []string{"me"}}, {Type: "OK", Count: 3}}},
				{Id: "other", Groups: []*pb.ReactionGroup{{Type: "OK", Count: 5}}},
			}, Mine: []*pb.MyReaction{{Id: "m", User: "me", Type: "OK"}, {Id: "m", User: "me", Type: "BLACKFACE", Cancelled: true}}})
		case PullStickers:
			p.Payload = pack(t, &pb.StickerList{Stickers: []*pb.Sticker{{Key: "image", SetId: "pack", Id: "st", Summary: &pb.StickerSummary{Title: "嗨"}}, {Key: "image"}, {Key: "../local"}}})
		case PutMessage:
			var req pb.Send
			if proto.Unmarshal(p.Payload, &req) != nil || req.Kind != 10 || req.Content.StickerSetId != "pack" || req.Content.StickerId != "st" || req.Content.FileKey != "image" {
				t.Fatal("invalid sticker request")
			}
			p.Payload = pack(t, &pb.Receipt{Message: &pb.Message{Chat: "chat", Id: "sent", Cid: req.Cid}})
		default:
			t.Fatalf("unexpected command %d", p.Command)
		}
		return proto.Marshal(&p)
	})
	chat := Chat{ID: "chat", SelfID: "me"}
	rows, err := c.Reactions(t.Context(), chat, []string{"m"})
	if err != nil || len(rows) != 1 || len(rows["m"]) != 2 || rows["m"][0].Mine || !rows["m"][1].Mine || rows["m"][1].Count != 3 {
		t.Fatal(rows, err)
	}
	list, err := c.Stickers(t.Context())
	if err != nil || len(list) != 1 || list[0].Title != "嗨" {
		t.Fatal(list, err)
	}
	if id, e := c.Post(t.Context(), chat, Draft{Key: "key", Sticker: list[0]}); e != nil || id != "sent" {
		t.Fatal(id, e)
	}
	if _, e := c.Post(t.Context(), chat, Draft{Key: "key", Sticker: list[0], Text: "草稿"}); e == nil {
		t.Fatal("unexpected caption")
	}
	wire, e := encodeFrame(&pb.Packet{Command: PushReactions, PayloadType: 1, Payload: pack(t, &pb.ReactionPush{Messages: []*pb.MessageReactions{{Id: "m"}}})}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	var changed []string
	messages, e := c.receive(t.Context(), wire, func(ids []string) error { changed = ids; return nil }, nil)
	if e != nil || len(messages) != 0 || len(changed) != 1 || changed[0] != "m" {
		t.Fatal(messages, changed, e)
	}
}

func TestStickerPagesAndRegion(t *testing.T) {
	c := New(Account{ID: "me"}, func(ctx context.Context, data []byte) ([]byte, error) {
		var p pb.Packet
		var q pb.StickerQuery
		if proto.Unmarshal(data, &p) != nil || p.Command != PullStickers || proto.Unmarshal(p.Payload, &q) != nil || q.Count < 182 {
			t.Fatal("expected favorites query")
		}
		page := &pb.StickerList{}
		switch q.Position {
		case 0:
			for i := q.Count; i > 0; i-- {
				page.Stickers = append(page.Stickers, &pb.Sticker{Key: "v2_" + strconv.Itoa(int(i)), Position: i})
			}
		case 1:
			page.Stickers = []*pb.Sticker{{Key: "v2_1"}, {Key: "../invalid"}, {Key: "last"}}
		default:
			t.Fatal(q.Position)
		}
		p.Payload = pack(t, page)
		return proto.Marshal(&p)
	})
	for _, tc := range []struct {
		origin string
		cdn    bool
	}{{"https://internal-api-lark-file.feishu.cn", true}, {"https://internal-api-lark-file.larksuite.com", false}} {
		media, err := c.WithMedia(&http.Client{}, tc.origin)
		if err != nil {
			t.Fatal(err)
		}
		list, err := media.Stickers(t.Context())
		if err != nil || len(list) != 501 || list[0].Key != "v2_500" || list[500].Key != "last" {
			t.Fatal(len(list), err)
		}
	if strings.HasPrefix(list[0].Thumbnail, "https://s1-imfile.feishucdn.com/static-resource/v1/v2_500~?") != tc.cdn {
		t.Fatal("wrong image region")
	}
	}
}

func TestDraftPartsAcceptsAllFeishuEmotionWireKeys(t *testing.T) {
	keys := []string{
		"Lark_Emoji_Glance_0",
		"Lark_Emoji_Sweat_0",
		"Lark_Emoji_Grin_0",
		"Lark_Emoji_Blush_0",
		"Lark_Emoji_Errr_0",
		"Lark_Emoji_haughty_0",
		"FullMoonFace",
		"ThanksFace",
		"SaluteFace",
		"ColdSweat",
		"Partying",
		"Coffee",
		"Done",
		"Fire",
		"Hundred",
		"AINailedIt",
		"2026",
	}
	for _, k := range keys {
		text := im.Emoji(k)
		parts, err := draftParts(Draft{
			Text:     text,
			Emotions: []im.Fragment{{Start: 0, End: len(text), Emotion: k}},
		})
		if err != nil || len(parts) != 1 || parts[0].emotion != k {
			t.Fatalf("draftParts rejected valid Feishu emotion %q: parts=%+v err=%v", k, parts, err)
		}
	}
}
