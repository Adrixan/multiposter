package bluesky

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var candidate = regexp.MustCompile(`(?i)https?://[^\s<>"\p{Z}]+|#[\p{L}\p{M}\p{N}_]+`)

type facet struct {
	Index struct {
		Start int `json:"byteStart"`
		End   int `json:"byteEnd"`
	} `json:"index"`
	Features []map[string]string `json:"features"`
}

// Regexp indices already count UTF-8 bytes. Consume whole URLs before
// hashtags so fragments never produce an overlapping tag.
func detect(text string) []facet {
	var out []facet
	for _, bounds := range candidate.FindAllStringIndex(text, -1) {
		start, end := bounds[0], bounds[1]
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' {
			continue
		}
		value := text[start:end]
		feature := map[string]string{}
		if value[0] == '#' {
			tag := value[1:]
			if len(tag) > 640 || strings.IndexFunc(tag, unicode.IsLetter) < 0 {
				continue
			}
			feature["$type"] = "app.bsky.richtext.facet#tag"
			feature["tag"] = tag
		} else {
			value = strings.TrimRight(value, ".,;:!?…'”’»]}")
			for strings.HasSuffix(value, ")") && strings.Count(value, ")") > strings.Count(value, "(") {
				value = strings.TrimSuffix(value, ")")
			}
			u, err := url.Parse(value)
			if err != nil || u.Hostname() == "" {
				continue
			}
			feature["$type"] = "app.bsky.richtext.facet#link"
			feature["uri"] = value
		}
		var f facet
		f.Index.Start, f.Index.End = start, start+len(value)
		f.Features = []map[string]string{feature}
		out = append(out, f)
	}
	return out
}
