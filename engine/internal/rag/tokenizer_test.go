package rag

import (
	"strings"
	"testing"
)

func TestChineseMixedCodeTokenizerAndChunker(t *testing.T) {
	toks := TokenizeForSearch("PostgreSQL权限隔离与 ThreeWayMerge 以及 authorization_epoch")
	for _, want := range []string{"postgresql", "权限", "隔离", "threewaymerge", "three", "way", "merge", "authorization", "epoch"} {
		if !strings.Contains(toks, want) {
			t.Fatalf("expected token %q in %q", want, toks)
		}
	}

	md := "# 总览\n\n介绍 Axiqra 架构。\n\n## 权限设计\n\n```go\nfunc Authorize() {}\n```\n"
	chunks := ChunkDocument("架构文档", "技术/核心", md)
	if len(chunks) < 1 {
		t.Fatalf("expected structured chunks, got %d", len(chunks))
	}
	found := false
	for _, ch := range chunks {
		if strings.Contains(ch.ContextualText, "func Authorize()") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected code block chunk in %+v", chunks)
	}

	// Dirty SQL LIKE wildcard escaping
	esc := escapeLike(`100%_test\path`)
	if esc != `100\%\_test\\path` {
		t.Fatalf("unexpected escapeLike: %q", esc)
	}
}

func TestChunkerBoundsOversizedUnbrokenSections(t *testing.T) {
	var b strings.Builder
	b.WriteString("# 大表\n\n")
	for i := 0; i < 200; i++ {
		b.WriteString("这是一行没有空行的超长表格内容，用来验证分块上限不会被无限撑大。\n")
	}
	chunks := ChunkDocument("大表", "技术/核心", b.String())
	if len(chunks) < 3 {
		t.Fatalf("expected oversized section to be split into multiple chunks, got %d", len(chunks))
	}
	for i, ch := range chunks {
		if n := len([]rune(strings.TrimSpace(ch.RawContent))); n > maxChunkRunes {
			t.Fatalf("chunk %d still oversized: %d runes (cap %d)", i, n, maxChunkRunes)
		}
	}
}
