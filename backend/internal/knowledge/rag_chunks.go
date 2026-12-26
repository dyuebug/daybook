package knowledge

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ragHeading = regexp.MustCompile("^ {0,3}(#{1,3})[ \\t]+(.+)$")
	ragFence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	ragList    = regexp.MustCompile("^[ \\t]*(?:[-+*]|[0-9]{1,9}[.)])[ \\t]+")
)

// 原始 Markdown 的连续片段可在源文档中定位。没有持久化副本，revision 变化后立即重算。
// 遇到超长单行才在句末或 UTF-8 边界拆开，相邻片段保留少量重叠。
func splitRAGBlock(block string, limit int, emit func(string)) {
	for len(block) > limit {
		cut := strings.LastIndexByte(block[:limit], '\n') + 1
		next := cut
		if cut == 0 {
			cut = limit
			for cut > 0 && !utf8.RuneStart(block[cut]) {
				cut--
			}
			if cut == 0 {
				return
			}
			if pos := strings.LastIndexAny(block[:cut], "。！？.!?；;，, "); pos >= limit/2 {
				_, width := utf8.DecodeRuneInString(block[pos:])
				cut = pos + width
				next = cut
			} else {
				next = cut - min(96, cut/5)
				for next < cut && !utf8.RuneStart(block[next]) {
					next++
				}
			}
		}
		emit(block[:cut])
		block = block[next:]
	}
	emit(block)
}

func ragBlockKind(line string) string {
	switch {
	case ragList.MatchString(line):
		return "list"
	case strings.Contains(line, "|"):
		return "table"
	default:
		return "paragraph"
	}
}

// 逐行扫描，围栏中即使出现空行和井号也不切换章节。顺序与检索词无关。
func walkRAGChunks(doc RAGSource, body string, budget int, emit func(RAGSource)) {
	if budget < 1 {
		return
	}
	path := [3]string{}
	section, kind, fence := "", "", ""
	start, pos := 0, 0
	flush := func(end int) {
		limit := min(1536, budget)
		if kind == "code" || kind == "table" || kind == "list" {
			limit = min(4096, budget)
		}
		splitRAGBlock(body[start:end], limit, func(piece string) {
			piece = strings.Trim(piece, "\r\n")
			if strings.TrimSpace(piece) == "" {
				return
			}
			doc.Ordinal++
			doc.Text = piece
			doc.Section = section
			emit(doc)
		})
		start, kind = end, ""
	}
	for pos < len(body) {
		end := strings.IndexByte(body[pos:], '\n')
		if end < 0 {
			end = len(body)
		} else {
			end += pos + 1
		}
		line := strings.TrimRight(body[pos:end], "\r\n")
		if fence != "" {
			plain := strings.TrimSpace(line)
			if strings.HasPrefix(plain, fence) && strings.Trim(plain, fence[:1]) == "" {
				fence = ""
				flush(end)
			}
		} else if match := ragFence.FindStringSubmatch(line); match != nil {
			flush(pos)
			kind, fence = "code", match[1]
		} else if h := ragHeading.FindStringSubmatch(line); h != nil {
			flush(pos)
			depth := len(h[1]) - 1
			clear(path[depth:])
			name := strings.TrimSpace(h[2])
			if len(name) > 360 {
				n := 360
				for !utf8.RuneStart(name[n]) {
					n--
				}
				name = name[:n]
			}
			path[depth] = name
			names := []string{}
			for _, p := range path {
				if p != "" {
					names = append(names, p)
				}
			}
			section = strings.Join(names, " / ")
			start = end
		} else if strings.TrimSpace(line) == "" {
			flush(pos)
			start = end
		} else {
			next := ragBlockKind(line)
			if kind == "list" && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")) {
				next = kind
			}
			if kind != "" && kind != next {
				flush(pos)
			}
			kind = next
		}
		pos = end
	}
	flush(len(body))
}

func ragChunkID(s RAGSource) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%s", s.DocumentID, s.Revision, s.Ordinal, s.Text)))
	return fmt.Sprintf("%x", sum[:16])
}
