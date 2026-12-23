package desktop

import (
	"strings"
	"testing"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func TestLongMessageCopy(t *testing.T) {
	a, tt := connected(t, &fakeService{allow: true})
	tt.SetSize(1050, 730)
	waitJobs(t, a, tt, 0)
	text := "长文说明\n\n详情 https://example.org/guide\n\n" + strings.Repeat("第一步，核对这段示例。\n```go\n  println(\"https://example.org/sample\")\n```\n\n继续下一段。\n", 18) + "最后一行  \n"
	m := im.Message{ID: "long", ChatID: "a", From: "me", Direction: "out", Scope: "chat", Type: 4, Created: 50, Content: text}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("复制代码"); ok || !tt.HasText(strings.TrimSuffix(text, "\n")) {
		t.Fatal("plain text split into code cards")
	}
	for _, delta := range []float32{-900, -450, 800} {
		tt.Scroll(680, 340, 0, delta)
		tt.Frame()
		tt.Frame()
		snapshot(t, tt, "long-message")
		r, ok := tt.Find("复制全文")
		if !ok || r.Y < 60 || r.Y+r.H > 580 {
			t.Fatal("full-copy button outside timeline", r)
		}
		click(t, tt, "复制全文")
		if tt.Clipboard() != text || !tt.HasText("已复制") {
			t.Fatal("full copy changed the original message or did not acknowledge the click", len(tt.Clipboard()))
		}
		tt.Advance(2 * time.Second)
	}
}

func TestCodeAndInlineLinks(t *testing.T) {
	a, _ := screen(t)
	example := "商品推荐结果：\n商品 1：[商品名称](https://example.org/one)\n商品 2：[商品名称](https://example.org/two)"
	inline := "详情（https://example.org）和 (https://example.org/2)。"
	post := im.Message{Type: 2, Content: example}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).AlignItems(ui.Start).Padding(16).Gap(14).Children(func() {
			a.body(c, post, colors(c).sidebar, 510)
			a.body(c, im.Message{Type: 4, Content: inline}, colors(c).sidebar, 510)
		})
	}, 550, 250)
	tt.Frame()
	snapshot(t, tt, "code")
	if !tt.HasText(example) || !tt.HasText(inline) {
		t.Fatal("fragmented paragraph")
	}
	click(t, tt, "复制代码")
	if tt.Clipboard() != example {
		t.Fatal("copy changed the source")
	}
	post.Content = "前文\n```go\n  print(\"https://example.org\")\n```\n后文"
	tt.Frame()
	click(t, tt, "复制代码")
	if tt.Clipboard() != "  print(\"https://example.org\")" || !tt.HasText("后文") {
		t.Fatal(tt.Clipboard())
	}
	post.Type, post.Content = 4, "```go\n  println(1)\n```"
	tt.Frame()
	click(t, tt, "复制代码")
	if tt.Clipboard() != "  println(1)" {
		t.Fatal("standalone code lost its copy action")
	}
	post.Type = 2
	post.Content = "查看 文档(https://example.org) 了解更多"
	post.Fragments = []im.Fragment{{Start: len("查看 "), End: strings.Index(post.Content, ")") + 1, Href: "https://example.org"}}
	tt.Frame()
	if !tt.HasText("查看 文档 了解更多") {
		t.Fatal("structured anchor split")
	}
}

func TestOrdinaryLinkListIsNotCode(t *testing.T) {
	m := im.Message{Type: 2, Content: "[设计](https://example.org/design)\n[研发](https://example.org/dev)"}
	if literalTemplate(m) {
		t.Fatal("distinct labels mistaken for a repeated placeholder")
	}
	m.Content = "[详情](https://example.org/design)\n[详情](https://example.org/dev)"
	m.Fragments = []im.Fragment{{Href: "https://example.org/design"}}
	if literalTemplate(m) {
		t.Fatal("explicit rich links must win")
	}
}
