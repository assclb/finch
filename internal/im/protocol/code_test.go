package protocol

import (
	"testing"

	"finch/internal/im/protocol/pb"
)

func TestCodeContainerWinsOverChildLinks(t *testing.T) {
	const content = "  网址 https://example.org"
	rich := &pb.Rich{Roots: []string{"code"}, Elements: &pb.Elements{Nodes: map[string]*pb.Element{
		"code": {Tag: 31, Children: []string{"text", "link"}},
		"text": {Tag: 1, Property: pack(t, &pb.TextValue{Text: "  网址 "})},
		"link": {Tag: 6, Property: pack(t, &pb.Link{Href: "https://example.org"})},
	}}}
	for kind, b := range map[int][]byte{2: pack(t, &pb.Post{Rich: rich}), 4: pack(t, &pb.Text{Rich: rich, Text: content})} {
		text, runs := displayBody(kind, b)
		if text != content || len(runs) != 1 || !runs[0].Code || runs[0].Start != 0 || runs[0].End != len(text) {
			t.Fatal(kind, text, runs)
		}
	}
}
