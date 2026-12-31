package harness

import "testing"

func TestExtractReply(t *testing.T) {
	screen := " ── 旧内容 ──\n用户提问：解释一下贝叶斯\n好的，这里是解释。\n第二行。\n────────────\n↑2.1k ↓115 $0.000 (zai-coding-cn)\n"
	if got := extractReply(screen); got != "好的，这里是解释。\n第二行。" {
		t.Fatalf("extractReply = %q", got)
	}
	if got := extractReply("no marker here\njust text"); got != "no marker here\njust text" {
		t.Fatal("without marker, return text as-is")
	}
}
