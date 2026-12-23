package protocol

import (
	"context"
	"testing"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestProfilesDecodesRichMemberCardFields(t *testing.T) {
	// Build a raw Chatter (Member) with extra fields:
	// 1=id, 2=name, 9=type(1=user), 11=bio, 13=en_name, 25=alias, 30=timezone{1="Asia/Shanghai"}, 36=status{1="会议中"}
	var tz []byte
	tz = protowire.AppendTag(tz, 1, protowire.BytesType)
	tz = protowire.AppendString(tz, "Asia/Shanghai")

	var status []byte
	status = protowire.AppendTag(status, 1, protowire.BytesType)
	status = protowire.AppendString(status, "会议中")

	var member []byte
	member = protowire.AppendTag(member, 1, protowire.BytesType)
	member = protowire.AppendString(member, "201")
	member = protowire.AppendTag(member, 2, protowire.BytesType)
	member = protowire.AppendString(member, "林青")
	member = protowire.AppendTag(member, 5, protowire.BytesType)
	member = protowire.AppendString(member, "https://example.com/a.webp")
	member = protowire.AppendTag(member, 9, protowire.VarintType)
	member = protowire.AppendVarint(member, 1)
	member = protowire.AppendTag(member, 11, protowire.BytesType)
	member = protowire.AppendString(member, "专注做轻快的工具")
	member = protowire.AppendTag(member, 13, protowire.BytesType)
	member = protowire.AppendString(member, "lin qing")
	member = protowire.AppendTag(member, 25, protowire.BytesType)
	member = protowire.AppendString(member, "老林")
	member = protowire.AppendTag(member, 30, protowire.BytesType)
	member = protowire.AppendBytes(member, tz)
	member = protowire.AppendTag(member, 36, protowire.BytesType)
	member = protowire.AppendBytes(member, status)

	var mapEntry []byte
	mapEntry = protowire.AppendTag(mapEntry, 1, protowire.BytesType)
	mapEntry = protowire.AppendString(mapEntry, "201")
	mapEntry = protowire.AppendTag(mapEntry, 2, protowire.BytesType)
	mapEntry = protowire.AppendBytes(mapEntry, member)

	var respPayload []byte
	respPayload = protowire.AppendTag(respPayload, 1, protowire.BytesType)
	respPayload = protowire.AppendBytes(respPayload, mapEntry)

	client := New(Account{ID: "100"}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		return proto.Marshal(&pb.Packet{
			Command:     PullMembers,
			PayloadType: 1,
			Cid:         pkt.Cid,
			Payload:     respPayload,
		})
	})

	got, err := client.Profiles(t.Context(), []string{"201"})
	if err != nil {
		t.Fatal(err)
	}
	p := got["201"]
	if p.Name != "林青" || p.Bio != "专注做轻快的工具" || p.EnName != "lin qing" || p.Alias != "老林" || p.TimeZone != "Asia/Shanghai" || p.Status != "会议中" || p.IsBot {
		t.Fatalf("unexpected profile: %+v", p)
	}
}
