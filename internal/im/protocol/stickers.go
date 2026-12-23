package protocol

import (
	"cmp"
	"context"
	"finch/internal/im/protocol/pb"
)

const PullStickers = 103

type Sticker struct {
	Key, SetID, ID, Title, Thumbnail, Original string
}

// Stickers returns the current account's saved items in service order.
func (c *Client) Stickers(ctx context.Context) ([]Sticker, error) {
	if c.user.ID == "" {
		return nil, ErrAccount
	}
	const pageSize = 500
	seen := map[string]bool{}
	var out []Sticker
	var pos int32
	for {
		var page pb.StickerList
		if err := c.call(ctx, PullStickers, &pb.StickerQuery{Position: pos, Count: pageSize}, &page); err != nil {
			return nil, err
		}
		for _, item := range page.Stickers {
			if item == nil {
				continue
			}
			img := item.Image
			key := cmp.Or(item.Key, img.GetImageKey(), img.GetKey(), img.GetOriginal().GetKey())
			if !validResource(key) || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Sticker{Key: key, SetID: item.SetId, ID: item.Id, Title: item.Summary.GetTitle(), Thumbnail: avatarURL(img.GetThumbnail(), img.GetThumbnailWebp(), img.GetMiddle(), img.GetOriginal())})
		}
		if len(page.Stickers) < pageSize {
			break
		}
		next := page.Stickers[len(page.Stickers)-1].GetPosition()
		if next <= 0 || (pos != 0 && next >= pos) {
			break
		}
		pos = next
	}
	return out, nil
}

// Feishu personal favorites commonly provide only an image key. Never send
// a different deployment's keys to the mainland image service.
func (c *MediaClient) Stickers(ctx context.Context) ([]Sticker, error) {
	list, err := c.Client.Stickers(ctx)
	if err == nil && c.origin == "https://internal-api-lark-file.feishu.cn" {
		for i, item := range list {
			if item.Thumbnail == "" {
				list[i].Original = "https://s1-imfile.feishucdn.com/static-resource/v1/" + item.Key + "~?image_size=noop&cut_type=&quality="
				list[i].Thumbnail = list[i].Original + "&format=png&sticker_format=.webp"
			}
		}
	}
	return list, err
}
