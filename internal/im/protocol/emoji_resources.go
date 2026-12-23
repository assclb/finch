package protocol

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

const maxCustomEmojiBytes = 512 << 10

// EmojiResource holds display metadata and image coordinates for a Feishu
// custom tenant or non-bundled reaction emoji returned by cmd 143.
type EmojiResource struct {
	Key        string
	Text       string
	ImageKey   string
	Width      int
	Height     int
	UseFileAPI bool
	Deleted    bool
}

// EmojiResources resolves metadata for unknown or enterprise-custom emoji keys
// via reactions.PullEmojiResourcesByEmojiKeysRequest (cmd=143).
func (c *Client) EmojiResources(ctx context.Context, keys []string) (map[string]EmojiResource, error) {
	if c.user.ID == "" {
		return nil, ErrAccount
	}
	want := make(map[string]bool, len(keys))
	var req []byte
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" || want[k] || len(want) >= 32 {
			continue
		}
		want[k] = true
		req = appendWireString(req, 1, k)
	}
	if len(want) == 0 {
		return nil, nil
	}
	req = appendWireVarint(req, 3, 1) // accessType = DEFAULT

	raw, _, err := c.callRaw(ctx, PullEmojiResourcesByKeys, req, true)
	if err != nil {
		return nil, err
	}
	return parseEmojiResourcesResponse(raw, want), nil
}

// DownloadEmojiResource fetches the encoded image bytes (PNG/WebP/GIF) for a
// resolved custom or non-bundled emoji resource.
func (c *MediaClient) DownloadEmojiResource(ctx context.Context, res EmojiResource) ([]byte, error) {
	if res.ImageKey == "" || !validResource(res.ImageKey) {
		return nil, ErrPacket
	}
	fileURL := c.origin + "/static-resource/v1/" + res.ImageKey
	var urls []string
	if strings.HasPrefix(strings.ToLower(c.origin), "https://") {
		cdnURL := "https://sf3-cn.feishucdn.com/obj/lark-reaction-cn/" + res.ImageKey
		if strings.Contains(strings.ToLower(c.origin), "larksuite.com") {
			cdnURL = "https://sf16-va.larksuitecdn.com/obj/lark-reaction-va/" + res.ImageKey
		}
		if res.UseFileAPI {
			urls = []string{fileURL, cdnURL}
		} else {
			urls = []string{cdnURL, fileURL}
		}
	} else {
		urls = []string{fileURL}
	}
	var lastErr error
	for _, endpoint := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := c.files.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxCustomEmojiBytes+1))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && readErr == nil && len(data) > 0 && len(data) <= maxCustomEmojiBytes {
			return data, nil
		}
		lastErr = fmt.Errorf("emoji resource HTTP %d", resp.StatusCode)
	}
	if lastErr == nil {
		lastErr = ErrPacket
	}
	return nil, lastErr
}

func parseEmojiResourcesResponse(raw []byte, want map[string]bool) map[string]EmojiResource {
	out := make(map[string]EmojiResource, len(want))
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			parseEmojiResourceSet(sb, want, out)
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return out
}

func parseEmojiResourceSet(raw []byte, want map[string]bool, out map[string]EmojiResource) {
	var setSource uint64
	var entries [][]byte
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			setSource = v
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			eb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			entries = append(entries, eb)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	for _, eb := range entries {
		res, ok := parseEmojiResourceItem(eb, setSource)
		if !ok {
			continue
		}
		if len(want) == 0 || want[res.Key] {
			out[res.Key] = res
		}
	}
}

type emojiImageInfo struct {
	key         string
	width       int
	height      int
	hasFileInfo bool
}

func parseEmojiImage(raw []byte) emojiImageInfo {
	var info emojiImageInfo
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return info
			}
			info.key = strings.TrimSpace(s)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return info
			}
			info.width = int(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return info
			}
			info.height = int(v)
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			fb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return info
			}
			if len(fb) > 0 {
				info.hasFileInfo = true
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return info
			}
			b = b[m:]
		}
	}
	return info
}

func parseEmojiResourceItem(raw []byte, setSource uint64) (EmojiResource, bool) {
	var res EmojiResource
	var defaultText, zhText string
	var fallbackKey string
	var defaultImg, zhImg emojiImageInfo
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return EmojiResource{}, false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return EmojiResource{}, false
			}
			res.Key = strings.TrimSpace(s)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			tb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return EmojiResource{}, false
			}
			b = b[m:]
			for len(tb) > 0 {
				tn, tt, k := protowire.ConsumeTag(tb)
				if k < 0 {
					break
				}
				tb = tb[k:]
				if tn == 1 && tt == protowire.BytesType {
					s, km := protowire.ConsumeString(tb)
					if km < 0 {
						break
					}
					defaultText = strings.TrimSpace(s)
					tb = tb[km:]
				} else if tn == 2 && tt == protowire.BytesType {
					kv, km := protowire.ConsumeBytes(tb)
					if km < 0 {
						break
					}
					tb = tb[km:]
					var lang, val string
					for len(kv) > 0 {
						kn, kt, kl := protowire.ConsumeTag(kv)
						if kl < 0 {
							break
						}
						kv = kv[kl:]
						if kt == protowire.BytesType && (kn == 1 || kn == 2) {
							s, sm := protowire.ConsumeString(kv)
							if sm < 0 {
								break
							}
							if kn == 1 {
								lang = strings.ToLower(strings.TrimSpace(s))
							} else {
								val = strings.TrimSpace(s)
							}
							kv = kv[sm:]
						} else {
							sm := protowire.ConsumeFieldValue(kn, kt, kv)
							if sm < 0 {
								break
							}
							kv = kv[sm:]
						}
					}
					if strings.HasPrefix(lang, "zh-cn") || lang == "zh_cn" {
						zhText = val
					}
				} else {
					km := protowire.ConsumeFieldValue(tn, tt, tb)
					if km < 0 {
						break
					}
					tb = tb[km:]
				}
			}
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return EmojiResource{}, false
			}
			fallbackKey = strings.TrimSpace(s)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return EmojiResource{}, false
			}
			res.Deleted = v != 0
			b = b[m:]
		case num == 6 && typ == protowire.BytesType:
			ib, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return EmojiResource{}, false
			}
			b = b[m:]
			for len(ib) > 0 {
				in, it, k := protowire.ConsumeTag(ib)
				if k < 0 {
					break
				}
				ib = ib[k:]
				if in == 1 && it == protowire.BytesType {
					im, km := protowire.ConsumeBytes(ib)
					if km < 0 {
						break
					}
					defaultImg = parseEmojiImage(im)
					ib = ib[km:]
				} else if in == 2 && it == protowire.BytesType {
					kv, km := protowire.ConsumeBytes(ib)
					if km < 0 {
						break
					}
					ib = ib[km:]
					var lang string
					var imgBytes []byte
					for len(kv) > 0 {
						kn, kt, kl := protowire.ConsumeTag(kv)
						if kl < 0 {
							break
						}
						kv = kv[kl:]
						if kn == 1 && kt == protowire.BytesType {
							s, sm := protowire.ConsumeString(kv)
							if sm < 0 {
								break
							}
							lang = strings.ToLower(strings.TrimSpace(s))
							kv = kv[sm:]
						} else if kn == 2 && kt == protowire.BytesType {
							vb, sm := protowire.ConsumeBytes(kv)
							if sm < 0 {
								break
							}
							imgBytes = vb
							kv = kv[sm:]
						} else {
							sm := protowire.ConsumeFieldValue(kn, kt, kv)
							if sm < 0 {
								break
							}
							kv = kv[sm:]
						}
					}
					if strings.HasPrefix(lang, "zh-cn") || lang == "zh_cn" {
						zhImg = parseEmojiImage(imgBytes)
					}
				} else {
					km := protowire.ConsumeFieldValue(in, it, ib)
					if km < 0 {
						break
					}
					ib = ib[km:]
				}
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return EmojiResource{}, false
			}
			b = b[m:]
		}
	}
	if res.Key == "" {
		return EmojiResource{}, false
	}
	res.Text = zhText
	if res.Text == "" {
		res.Text = defaultText
	}
	chosen := zhImg
	if chosen.key == "" {
		chosen = defaultImg
	}
	res.ImageKey = chosen.key
	if res.ImageKey == "" {
		res.ImageKey = fallbackKey
	}
	res.Width = chosen.width
	res.Height = chosen.height
	res.UseFileAPI = chosen.hasFileInfo || setSource == 3
	return res, true
}
