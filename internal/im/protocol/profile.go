package protocol

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

type Profile struct {
	Name       string
	AvatarURL  string
	EnName     string
	Alias      string
	Bio        string
	Status     string
	TimeZone   string
	Department string
	Tenant     string
	Email      string
	City       string
	EmployeeID string
	LeaderName string
	IsBot      bool
	OrgLoaded  bool
}

func avatarURL(images ...*pb.Avatar) string {
	for _, image := range images {
		for _, urls := range [][]string{image.GetUrls(), image.GetSecureUrls()} {
			for _, raw := range urls {
				if raw = strings.TrimSpace(raw); strings.HasPrefix(raw, "https://") {
					return raw
				}
			}
		}
	}
	return ""
}

func firstStringField(raw []byte, target protowire.Number) string {
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return ""
		}
		raw = raw[n:]
		if num == target && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return ""
			}
			return strings.TrimSpace(s)
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			return ""
		}
		raw = raw[m:]
	}
	return ""
}

func decodeMemberExtras(m *pb.Member, p *Profile) {
	raw := m.ProtoReflect().GetUnknown()
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return
		}
		raw = raw[n:]
		switch {
		case num == 9 && typ == protowire.VarintType:
			v, k := protowire.ConsumeVarint(raw)
			if k < 0 {
				return
			}
			p.IsBot = v == 2
			raw = raw[k:]
		case num == 11 && typ == protowire.BytesType:
			s, k := protowire.ConsumeString(raw)
			if k < 0 {
				return
			}
			p.Bio = strings.TrimSpace(s)
			raw = raw[k:]
		case num == 13 && typ == protowire.BytesType:
			s, k := protowire.ConsumeString(raw)
			if k < 0 {
				return
			}
			p.EnName = strings.TrimSpace(s)
			raw = raw[k:]
		case num == 25 && typ == protowire.BytesType:
			s, k := protowire.ConsumeString(raw)
			if k < 0 {
				return
			}
			p.Alias = strings.TrimSpace(s)
			raw = raw[k:]
		case num == 30 && typ == protowire.BytesType:
			b, k := protowire.ConsumeBytes(raw)
			if k < 0 {
				return
			}
			if tz := firstStringField(b, 1); tz != "" {
				p.TimeZone = tz
			}
			raw = raw[k:]
		case num == 36 && typ == protowire.BytesType:
			b, k := protowire.ConsumeBytes(raw)
			if k < 0 {
				return
			}
			if st := firstStringField(b, 1); st != "" && p.Status == "" {
				p.Status = st
			}
			raw = raw[k:]
		default:
			k := protowire.ConsumeFieldValue(num, typ, raw)
			if k < 0 {
				return
			}
			raw = raw[k:]
		}
	}
}

// Profiles looks up only the requested account IDs. Chat IDs and display
// names do not identify individual members of a group.
func (c *Client) Profiles(ctx context.Context, ids []string) (map[string]Profile, error) {
	result := make(map[string]Profile)
	for group := range slices.Chunk(ids, 40) {
		req := &pb.MemberRequest{Ids: group}
		reqBytes, err := proto.Marshal(req)
		if err != nil {
			return nil, err
		}
		payload, isAck, err := c.callRaw(ctx, PullMembers, reqBytes, true)
		if err != nil {
			return nil, err
		}
		var data pb.MemberResponse
		if err := proto.Unmarshal(payload, &data); err != nil {
			return nil, err
		}
		if isAck && !hasReadResult(PullMembers, req, &data) {
			return nil, ErrPacket
		}
		for _, id := range group {
			m := data.Members[id]
			if m == nil {
				continue
			}
			if m.Id != "" && m.Id != id {
				return nil, ErrPacket
			}
			set := m.Avatars
			url := cmp.Or(avatarURL(set.GetThumbnail(), set.GetThumbnailWebp(), m.Image), avatarURL(set.GetMiddle(), set.GetOriginal()), m.AvatarUrl)
			p := Profile{Name: m.Name, AvatarURL: url}
			decodeMemberExtras(m, &p)
			result[id] = p
		}
	}
	return result, nil
}

// UserProfile fetches organization profile details (department, tenant, email,
// city, employee ID, direct manager) via users.PullUserProfileRequest (cmd=5017).
func (c *Client) UserProfile(ctx context.Context, userID string) (Profile, error) {
	if c.user.ID == "" {
		return Profile{}, ErrAccount
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(userID), 10, 64)
	if err != nil || uid <= 0 {
		return Profile{}, ErrPacket
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(uid))
	if userID == c.user.ID {
		req = protowire.AppendTag(req, 3, protowire.VarintType)
		req = protowire.AppendVarint(req, 1)
	}
	raw, _, err := c.callRaw(ctx, PullUserProfile, req, true)
	if err != nil {
		return Profile{}, err
	}
	p := Profile{OrgLoaded: true}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			switch num {
			case 1:
				p.Department = strings.TrimSpace(string(v))
			case 2:
				p.Tenant = strings.TrimSpace(string(v))
			case 3:
				p.Bio = strings.TrimSpace(string(v))
			case 5:
				p.Email = strings.TrimSpace(string(v))
			case 6:
				p.LeaderName = firstStringField(v, 2)
			case 7:
				p.Name = strings.TrimSpace(string(v))
			case 9:
				p.City = strings.TrimSpace(string(v))
			case 10:
				p.EmployeeID = strings.TrimSpace(string(v))
			case 11:
				p.EnName = strings.TrimSpace(string(v))
			case 24:
				p.Alias = strings.TrimSpace(string(v))
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return p, nil
}
