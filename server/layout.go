package server

import (
	"strings"

	"github.com/rivo/uniseg"
)

// wrapBannerBody is only applied to generated presentation text, never full user
// artwork. Our renderer emits SGR codes before whole grapheme clusters. Copy
// those complete tokens unchanged, and count only the display cells of text.
func wrapBannerBody(text string, columns int) string {
	var b strings.Builder
	column := 0
	for len(text) > 0 {
		if strings.HasPrefix(text, "\x1b[") {
			if end := strings.IndexByte(text, 'm'); end >= 0 {
				b.WriteString(text[:end+1])
				text = text[end+1:]
				continue
			}
		}
		end := strings.IndexByte(text, '\x1b')
		if end <= 0 {
			end = len(text)
		}
		g := uniseg.NewGraphemes(text[:end])
		for g.Next() {
			if g.Str() == "\n" {
				b.WriteByte('\n')
				column = 0
				continue
			}
			if column > 0 && column+g.Width() > columns {
				b.WriteByte('\n')
				column = 0
			}
			b.WriteString(g.Str())
			column += g.Width()
		}
		text = text[end:]
	}
	return b.String()
}
