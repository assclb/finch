package protocol

import (
	"strings"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestDecodeVoiceVideoShareLocationAndDocs(t *testing.T) {
	// 1. AudioContent with duration=12400ms and AudioRecognition.recognitionResult
	var rec []byte
	rec = protowire.AppendTag(rec, 1, protowire.BytesType)
	rec = protowire.AppendString(rec, "下午三点开会")
	var audioBody []byte
	audioBody = protowire.AppendTag(audioBody, 1, protowire.BytesType)
	audioBody = protowire.AppendString(audioBody, "audio-key-1")
	audioBody = protowire.AppendTag(audioBody, 2, protowire.VarintType)
	audioBody = protowire.AppendVarint(audioBody, 12400)
	audioBody = protowire.AppendTag(audioBody, 3, protowire.VarintType)
	audioBody = protowire.AppendVarint(audioBody, 4096)
	audioBody = protowire.AppendTag(audioBody, 4, protowire.BytesType)
	audioBody = protowire.AppendBytes(audioBody, rec)

	voiceMsg, err := message(&pb.Message{
		Id: "v1", Chat: "c1", ChatType: 1, Sender: "201", Kind: im.AudioMessage, Created: 100, Body: audioBody,
	}, Chat{ID: "c1", SelfID: "100"})
	if err != nil {
		t.Fatal(err)
	}
	if voiceMsg.Attachment == nil || voiceMsg.Attachment.Duration != 12400 || voiceMsg.Attachment.Transcript != "下午三点开会" {
		t.Fatalf("unexpected voice attachment: %+v", voiceMsg.Attachment)
	}
	if !strings.Contains(voiceMsg.Content, "12\"") || !strings.Contains(voiceMsg.Content, "下午三点开会") {
		t.Fatalf("unexpected voice content: %q", voiceMsg.Content)
	}

	// 2. ShareUserCardContent
	var userCard []byte
	userCard = protowire.AppendTag(userCard, 1, protowire.BytesType)
	userCard = protowire.AppendString(userCard, "202")
	userCard = protowire.AppendTag(userCard, 3, protowire.BytesType)
	userCard = protowire.AppendString(userCard, "张伟")
	userMsg, err := message(&pb.Message{
		Id: "u1", Chat: "c1", ChatType: 2, Sender: "201", Kind: im.ShareUserMessage, Created: 101, Body: userCard,
	}, Chat{ID: "c1", SelfID: "100"})
	if err != nil {
		t.Fatal(err)
	}
	if userMsg.Share == nil || userMsg.Share.Kind != "user" || userMsg.Share.ID != "202" || userMsg.Share.Title != "张伟" {
		t.Fatalf("unexpected share user: %+v", userMsg.Share)
	}

	// 3. ShareGroupChatContent (SDK entities.Chat: id=1, lastMessageId=3, name=4, description=11, memberCount=12)
	var innerChat []byte
	innerChat = protowire.AppendTag(innerChat, 1, protowire.BytesType)
	innerChat = protowire.AppendString(innerChat, "g-999")
	innerChat = protowire.AppendTag(innerChat, 3, protowire.BytesType)
	innerChat = protowire.AppendString(innerChat, "71234567890")
	innerChat = protowire.AppendTag(innerChat, 4, protowire.BytesType)
	innerChat = protowire.AppendString(innerChat, "客户端研发群")
	innerChat = protowire.AppendTag(innerChat, 12, protowire.VarintType)
	innerChat = protowire.AppendVarint(innerChat, 42)
	var groupCard []byte
	groupCard = protowire.AppendTag(groupCard, 1, protowire.BytesType)
	groupCard = protowire.AppendBytes(groupCard, innerChat)
	groupMsg, err := message(&pb.Message{
		Id: "g1", Chat: "c1", ChatType: 2, Sender: "201", Kind: im.ShareGroupMessage, Created: 102, Body: groupCard,
	}, Chat{ID: "c1", SelfID: "100"})
	if err != nil {
		t.Fatal(err)
	}
	if groupMsg.Share == nil || groupMsg.Share.Kind != "group" || groupMsg.Share.ID != "g-999" || groupMsg.Share.Title != "客户端研发群" {
		t.Fatalf("unexpected share group: %+v", groupMsg.Share)
	}

	// 4. LocationContent
	var desc []byte
	desc = protowire.AppendTag(desc, 1, protowire.BytesType)
	desc = protowire.AppendString(desc, "广州塔")
	desc = protowire.AppendTag(desc, 2, protowire.BytesType)
	desc = protowire.AppendString(desc, "海珠区阅江西路222号")
	var locBody []byte
	locBody = protowire.AppendTag(locBody, 1, protowire.BytesType)
	locBody = protowire.AppendBytes(locBody, desc)
	locBody = protowire.AppendTag(locBody, 2, protowire.BytesType)
	locBody = protowire.AppendString(locBody, "113.3245")
	locBody = protowire.AppendTag(locBody, 3, protowire.BytesType)
	locBody = protowire.AppendString(locBody, "23.1064")
	locMsg, err := message(&pb.Message{
		Id: "l1", Chat: "c1", ChatType: 2, Sender: "201", Kind: im.LocationMessage, Created: 103, Body: locBody,
	}, Chat{ID: "c1", SelfID: "100"})
	if err != nil {
		t.Fatal(err)
	}
	if locMsg.Share == nil || locMsg.Share.Kind != "location" || locMsg.Share.Title != "广州塔" || locMsg.Share.Lat != "23.1064" {
		t.Fatalf("unexpected location: %+v", locMsg.Share)
	}

	// 5. Post with tag=22 DOCS resolved via docEntity field 9
	post := &pb.Post{
		Rich: &pb.Rich{
			Roots: []string{"doc1"},
			Elements: &pb.Elements{
				Nodes: map[string]*pb.Element{
					"doc1": {Tag: 22},
				},
			},
		},
	}
	postRaw, _ := proto.Marshal(post)
	var docElem []byte
	docElem = protowire.AppendTag(docElem, 1, protowire.BytesType)
	docElem = protowire.AppendString(docElem, "Q4 架构设计文档")
	var mapEntry []byte
	mapEntry = protowire.AppendTag(mapEntry, 1, protowire.BytesType)
	mapEntry = protowire.AppendString(mapEntry, "doc1")
	mapEntry = protowire.AppendTag(mapEntry, 2, protowire.BytesType)
	mapEntry = protowire.AppendBytes(mapEntry, docElem)
	var docEntity []byte
	docEntity = protowire.AppendTag(docEntity, 1, protowire.BytesType)
	docEntity = protowire.AppendBytes(docEntity, mapEntry)
	postRaw = protowire.AppendTag(postRaw, 9, protowire.BytesType)
	postRaw = protowire.AppendBytes(postRaw, docEntity)

	content, _ := displayBody(2, postRaw)
	if !strings.Contains(content, "Q4 架构设计文档") {
		t.Fatalf("expected resolved doc title, got %q", content)
	}
}

func TestNestedTranscriptDecoding(t *testing.T) {
	innerText, _ := proto.Marshal(&pb.Text{Text: "内层讨论内容"})
	innerRec, _ := proto.Marshal(&pb.Transcript{
		Name: "内层小组",
		Messages: []*pb.Message{
			{Id: "i1", Sender: "201", Kind: 4, Created: 100, Body: innerText},
		},
	})
	outerRec, _ := proto.Marshal(&pb.Transcript{
		Name: "外层群聊",
		Messages: []*pb.Message{
			{Id: "o1", Sender: "202", Kind: im.TranscriptMessage, Created: 200, Body: innerRec},
		},
	})
	got := decodeTranscript(outerRec)
	if len(got.Record) != 1 || got.Record[0].Nested == nil {
		t.Fatalf("expected nested transcript line, got %+v", got.Record)
	}
	nested := got.Record[0].Nested
	if len(nested.Record) != 1 || !strings.Contains(nested.Content, "内层讨论内容") {
		t.Fatalf("unexpected nested transcript content: %+v", nested)
	}
}
