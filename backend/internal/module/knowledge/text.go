package knowledge

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	pdf "github.com/ledongthuc/pdf"
)

// Text extraction limits (docs/risks.md R11, docs/architecture.md section 7).
const (
	MaxExtractedTextChars = 2_000_000
	MaxPDFPages           = 200
)

// NormalizeText converts raw extracted text into a canonical form: valid
// UTF-8, LF line endings, control characters removed (except \n and \t),
// leading/trailing whitespace trimmed.
func NormalizeText(raw string) string {
	s := strings.ToValidUTF8(raw, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\uFEFF' || r == '\u200B':
			// strip BOM / zero-width space
		case unicode.IsControl(r):
			// drop other control characters
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// ExtractPDFText extracts plain text from a PDF using the pure-Go
// ledongthuc/pdf library. It rejects PDFs with more than maxPages pages,
// enforces MaxExtractedTextChars while collecting pages, and recovers from
// parser panics on malformed files.
func ExtractPDFText(data []byte, maxPages int) (text string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			text = ""
			err = errors.New("PDF 解析失败：文件格式异常")
		}
	}()
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("PDF 解析失败：无法读取文件结构")
	}
	pages := reader.NumPage()
	if pages <= 0 {
		return "", errors.New("未提取到文本（PDF 没有可用页面）")
	}
	if maxPages > 0 && pages > maxPages {
		return "", fmt.Errorf("PDF 页数超过上限（最多 %d 页）", maxPages)
	}
	var b strings.Builder
	totalRunes := 0
	for i := 1; i <= pages; i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}
		pageText, pageErr := page.GetPlainText(nil)
		if pageErr != nil || pageText == "" {
			continue
		}
		totalRunes += utf8.RuneCountInString(pageText)
		if totalRunes > MaxExtractedTextChars {
			return "", fmt.Errorf("文档文本超过 %d 字符上限", MaxExtractedTextChars)
		}
		b.WriteString(pageText)
		b.WriteByte('\n')
	}
	if strings.TrimSpace(b.String()) == "" {
		return "", errors.New("未提取到文本（可能是扫描版 PDF）")
	}
	return b.String(), nil
}

// ExtractTextFromFile extracts normalized text from a .txt/.md/.pdf file.
func ExtractTextFromFile(fileName string, data []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	var raw string
	switch ext {
	case ".txt", ".md":
		raw = string(data)
	case ".pdf":
		text, err := ExtractPDFText(data, MaxPDFPages)
		if err != nil {
			return "", err
		}
		raw = text
	default:
		return "", fmt.Errorf("不支持的文件类型 %s", ext)
	}
	normalized := NormalizeText(raw)
	if normalized == "" {
		return "", errors.New("未提取到文本")
	}
	if utf8.RuneCountInString(normalized) > MaxExtractedTextChars {
		return "", fmt.Errorf("文档文本超过 %d 字符上限", MaxExtractedTextChars)
	}
	return normalized, nil
}

// SplitChunks splits normalized text into chunks of at most chunkSize runes
// with a character overlap of overlap runes. When possible a chunk ends at a
// paragraph boundary (\n\n), then sentence-ending punctuation, then newline,
// then whitespace; otherwise it is hard-cut at chunkSize.
func SplitChunks(text string, chunkSize, overlap int) []string {
	if chunkSize <= 0 {
		return nil
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= chunkSize {
		overlap = chunkSize - 1
	}
	runes := []rune(text)
	n := len(runes)
	if n == 0 {
		return []string{}
	}
	if n <= chunkSize {
		s := strings.TrimSpace(string(runes))
		if s == "" {
			return []string{}
		}
		return []string{s}
	}

	chunks := make([]string, 0, n/chunkSize+1)
	pos := 0
	for pos < n {
		hardEnd := pos + chunkSize
		if hardEnd > n {
			hardEnd = n
		}
		end := hardEnd
		if hardEnd < n {
			minChunk := chunkSize / 4
			if overlap+1 > minChunk {
				minChunk = overlap + 1
			}
			if minChunk < 1 {
				minChunk = 1
			}
			searchStart := pos + minChunk
			if searchStart > hardEnd-1 {
				searchStart = hardEnd - 1
			}
			if idx := findParagraphBreak(runes, searchStart, hardEnd); idx > 0 {
				end = idx
			} else if idx := findBreak(runes, searchStart, hardEnd, isSentenceEnd); idx > 0 {
				end = idx
			} else if idx := findBreak(runes, searchStart, hardEnd, func(r rune) bool { return r == '\n' }); idx > 0 {
				end = idx
			} else if idx := findBreak(runes, searchStart, hardEnd, unicode.IsSpace); idx > 0 {
				end = idx
			}
		}
		chunkText := strings.TrimSpace(string(runes[pos:end]))
		if chunkText != "" {
			chunks = append(chunks, chunkText)
		}
		if end >= n {
			break
		}
		next := end - overlap
		if next <= pos {
			next = pos + 1
		}
		pos = next
	}
	return chunks
}

func findParagraphBreak(runes []rune, start, end int) int {
	for i := end - 2; i >= start; i-- {
		if runes[i] == '\n' && runes[i+1] == '\n' {
			return i + 2
		}
	}
	return -1
}

func isSentenceEnd(r rune) bool {
	switch r {
	case '。', '！', '？', '.', '!', '?', '；', ';':
		return true
	default:
		return false
	}
}

func findBreak(runes []rune, start, end int, match func(rune) bool) int {
	for i := end - 1; i >= start; i-- {
		if match(runes[i]) {
			return i + 1
		}
	}
	return -1
}
