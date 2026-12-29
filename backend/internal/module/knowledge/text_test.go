package knowledge

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeText(t *testing.T) {
	in := "\ufeff  Hello\r\nWorld\rNext\u200b\x00\x07 end\t \n"
	got := NormalizeText(in)
	want := "Hello\nWorld\nNext end"
	if got != want {
		t.Fatalf("NormalizeText = %q, want %q", got, want)
	}
	if got := NormalizeText(" \r\n\t "); got != "" {
		t.Fatalf("blank input normalized to %q, want empty", got)
	}
}

func TestSplitChunks(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		if got := SplitChunks("", 100, 10); len(got) != 0 {
			t.Fatalf("got %v, want empty", got)
		}
		if got := SplitChunks("   \n\n  ", 100, 10); len(got) != 0 {
			t.Fatalf("blank got %v, want empty", got)
		}
		if got := SplitChunks("abc", 0, 0); got != nil {
			t.Fatalf("zero chunk size got %v, want nil", got)
		}
	})

	t.Run("short text single chunk trimmed", func(t *testing.T) {
		got := SplitChunks("  hello world  ", 100, 10)
		if len(got) != 1 || got[0] != "hello world" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("exact chunk size", func(t *testing.T) {
		text := strings.Repeat("a", 100)
		got := SplitChunks(text, 100, 10)
		if len(got) != 1 || got[0] != text {
			t.Fatalf("got %d chunks, first len %d", len(got), len(got[0]))
		}
	})

	t.Run("chinese hard cut respects rune count and overlap", func(t *testing.T) {
		text := strings.Repeat("中", 250)
		chunks := SplitChunks(text, 100, 20)
		if len(chunks) != 3 {
			t.Fatalf("got %d chunks, want 3", len(chunks))
		}
		for i, c := range chunks {
			if n := utf8.RuneCountInString(c); n > 100 {
				t.Fatalf("chunk %d has %d runes > 100", i, n)
			}
		}
		if got := strings.Count(chunks[0], "中"); got != 100 {
			t.Fatalf("chunk 0 length = %d, want 100", got)
		}
		// Chunk 1 starts 80 runes into chunk 0, so chunks[0] suffix of 20 and
		// chunks[1] prefix of 20 are both "中" repeated; verify positions by length.
		if n := utf8.RuneCountInString(chunks[1]); n != 100 {
			t.Fatalf("chunk 1 length = %d, want 100", n)
		}
		if n := utf8.RuneCountInString(chunks[2]); n != 90 {
			t.Fatalf("chunk 2 length = %d, want 90", n)
		}
	})

	t.Run("overlap zero avoids duplicate text", func(t *testing.T) {
		text := strings.Repeat("b", 100) + strings.Repeat("c", 100)
		chunks := SplitChunks(text, 100, 0)
		if len(chunks) != 2 {
			t.Fatalf("got %d chunks, want 2", len(chunks))
		}
		if chunks[0] != strings.Repeat("b", 100) || chunks[1] != strings.Repeat("c", 100) {
			t.Fatalf("unexpected chunks")
		}
	})

	t.Run("paragraph boundary preferred", func(t *testing.T) {
		first := strings.Repeat("甲", 60)
		second := strings.Repeat("乙", 60)
		text := first + "\n\n" + second
		chunks := SplitChunks(text, 100, 0)
		if len(chunks) != 2 {
			t.Fatalf("got %d chunks: %q", len(chunks), chunks)
		}
		if chunks[0] != first {
			t.Fatalf("chunk 0 = %q, want first paragraph", chunks[0])
		}
		if chunks[1] != second {
			t.Fatalf("chunk 1 = %q, want second paragraph", chunks[1])
		}
	})

	t.Run("sentence punctuation preferred", func(t *testing.T) {
		text := strings.Repeat("A", 40) + "。" + strings.Repeat("B", 40) + "。" + strings.Repeat("C", 40)
		chunks := SplitChunks(text, 100, 0)
		if len(chunks) < 2 {
			t.Fatalf("got %d chunks", len(chunks))
		}
		for i, c := range chunks {
			if n := utf8.RuneCountInString(c); n > 100 {
				t.Fatalf("chunk %d too long: %d", i, n)
			}
		}
		if !strings.HasSuffix(chunks[0], "。") {
			t.Fatalf("chunk 0 should end at sentence punctuation, got %q", chunks[0])
		}
	})

	t.Run("english whitespace boundary", func(t *testing.T) {
		text := strings.Repeat("word ", 60)
		chunks := SplitChunks(text, 100, 10)
		if len(chunks) < 2 {
			t.Fatalf("got %d chunks", len(chunks))
		}
		for i, c := range chunks {
			if n := utf8.RuneCountInString(c); n > 100 {
				t.Fatalf("chunk %d too long: %d", i, n)
			}
		}
	})

	t.Run("overlap close to chunk size terminates", func(t *testing.T) {
		text := strings.Repeat("x", 350)
		chunks := SplitChunks(text, 100, 99)
		if len(chunks) == 0 || len(chunks) > 350 {
			t.Fatalf("unexpected chunk count %d", len(chunks))
		}
		for i, c := range chunks {
			if n := utf8.RuneCountInString(c); n > 100 {
				t.Fatalf("chunk %d too long: %d", i, n)
			}
		}
	})

	t.Run("mixed chinese english", func(t *testing.T) {
		text := "FlowPilot 是一个工作流平台。它支持 LLM 节点、HTTP 节点与知识库检索。\n\n第二段：Hello world! " + strings.Repeat("测试内容。", 40)
		chunks := SplitChunks(text, 120, 20)
		if len(chunks) < 2 {
			t.Fatalf("got %d chunks", len(chunks))
		}
		for i, c := range chunks {
			if n := utf8.RuneCountInString(c); n > 120 {
				t.Fatalf("chunk %d too long: %d", i, n)
			}
			if strings.TrimSpace(c) == "" {
				t.Fatalf("chunk %d empty", i)
			}
		}
	})

	t.Run("negative overlap treated as zero", func(t *testing.T) {
		text := strings.Repeat("z", 150)
		chunks := SplitChunks(text, 100, -5)
		if len(chunks) != 2 {
			t.Fatalf("got %d chunks, want 2", len(chunks))
		}
	})
}

// buildPDF constructs a minimal valid PDF with one page per content string.
func buildPDF(contents []string) []byte {
	var objects [][]byte
	// Reserve object numbers: 1 catalog, 2 pages, 3 font, then page/content pairs.
	pageObjNums := make([]int, len(contents))
	contentObjNums := make([]int, len(contents))
	next := 4
	for i := range contents {
		pageObjNums[i] = next
		contentObjNums[i] = next + 1
		next += 2
	}
	objects = append(objects, []byte("<< /Type /Catalog /Pages 2 0 R >>"))
	var kids strings.Builder
	for _, n := range pageObjNums {
		fmt.Fprintf(&kids, "%d 0 R ", n)
	}
	objects = append(objects, []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.TrimSpace(kids.String()), len(contents))))
	objects = append(objects, []byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))
	for i, text := range contents {
		objects = append(objects, []byte(fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>",
			contentObjNums[i])))
		escaped := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(text)
		stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", escaped)
		objects = append(objects, []byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)))
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objects)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefPos)
	return buf.Bytes()
}

func TestExtractPDFText(t *testing.T) {
	t.Run("extracts text from multiple pages", func(t *testing.T) {
		data := buildPDF([]string{"Hello PDF", "Second Page"})
		text, err := ExtractPDFText(data, 10)
		if err != nil {
			t.Fatalf("ExtractPDFText: %v", err)
		}
		if !strings.Contains(text, "Hello PDF") || !strings.Contains(text, "Second Page") {
			t.Fatalf("unexpected text %q", text)
		}
	})

	t.Run("page limit enforced", func(t *testing.T) {
		data := buildPDF([]string{"one", "two", "three"})
		if _, err := ExtractPDFText(data, 2); err == nil || !strings.Contains(err.Error(), "页数超过上限") {
			t.Fatalf("got err %v, want page limit error", err)
		}
	})

	t.Run("empty pdf reports no text", func(t *testing.T) {
		data := buildPDF([]string{"", ""})
		_, err := ExtractPDFText(data, 10)
		if err == nil || !strings.Contains(err.Error(), "未提取到文本") {
			t.Fatalf("got err %v, want no-text error", err)
		}
	})

	t.Run("malformed input returns error", func(t *testing.T) {
		if _, err := ExtractPDFText([]byte("not a pdf"), 10); err == nil {
			t.Fatal("expected error for malformed PDF")
		}
		if _, err := ExtractPDFText([]byte("%PDF-1.4\n"), 10); err == nil {
			t.Fatal("expected error for truncated PDF")
		}
	})
}

func TestExtractTextFromFile(t *testing.T) {
	if got, err := ExtractTextFromFile("notes.txt", []byte("a\r\nb")); err != nil || got != "a\nb" {
		t.Fatalf("txt: got %q err %v", got, err)
	}
	if got, err := ExtractTextFromFile("readme.MD", []byte("# Title\ncontent")); err != nil || got != "# Title\ncontent" {
		t.Fatalf("md: got %q err %v", got, err)
	}
	if _, err := ExtractTextFromFile("a.docx", []byte("x")); err == nil || !strings.Contains(err.Error(), "不支持的文件类型") {
		t.Fatalf("docx: got err %v", err)
	}
	if _, err := ExtractTextFromFile("empty.txt", []byte("  \n\t ")); err == nil || !strings.Contains(err.Error(), "未提取到文本") {
		t.Fatalf("empty: got err %v", err)
	}
	if _, err := ExtractTextFromFile("big.txt", []byte(strings.Repeat("a", MaxExtractedTextChars+1))); err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("big: got err %v", err)
	}
	pdfData := buildPDF([]string{"PDF file text"})
	if got, err := ExtractTextFromFile("doc.pdf", pdfData); err != nil || !strings.Contains(got, "PDF file text") {
		t.Fatalf("pdf: got %q err %v", got, err)
	}
}
