package app

import (
	"strings"
	"testing"
)

func TestSplitProgressiveChunksPreservesText(t *testing.T) {
	cases := []string{
		"hello world!",
		" سلام دنیا! ",
		"hello  world\nagain",
		"فارسی English mixed",
	}
	for _, input := range cases {
		chunks := splitProgressiveChunks(input)
		if got := strings.Join(chunks, ""); got != input {
			t.Fatalf("splitProgressiveChunks(%q) joined = %q, want %q", input, got, input)
		}
		for _, chunk := range chunks {
			if chunk == "" {
				t.Fatalf("splitProgressiveChunks(%q) returned an empty chunk", input)
			}
		}
	}
}
