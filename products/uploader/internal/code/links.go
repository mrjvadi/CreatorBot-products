package code

import (
	"regexp"
	"unicode/utf16"
)

// linkPattern is what "remove links" removes from a caption: web addresses,
// t.me links and @mentions.
var linkPattern = regexp.MustCompile(`(?i)\b(?:https?://|www\.|t\.me/)\S+|@\w+`)

// StripLinks removes links from a caption (P-41) and keeps the formatting of
// what is left correct.
//
// Removed: text matching linkPattern, and the text under "url" and "mention"
// entities. A "text_link" (words that open a link) keeps its words and loses
// the link, because dropping the words would change the sentence. Entities
// are re-aligned in UTF-16 units; one that lost all its text is dropped.
func StripLinks(caption string, ents []Entity) (string, []Entity) {
	if caption == "" {
		return caption, ents
	}
	units := utf16.Encode([]rune(caption))
	del := make([]bool, len(units))

	// Byte offsets from the regexp to UTF-16 offsets.
	byteToUnit := make(map[int]int, len(caption)+1)
	u := 0
	for i, r := range caption {
		byteToUnit[i] = u
		if r >= 0x10000 {
			u += 2
		} else {
			u++
		}
	}
	byteToUnit[len(caption)] = u
	for _, m := range linkPattern.FindAllStringIndex(caption, -1) {
		for k := byteToUnit[m[0]]; k < byteToUnit[m[1]]; k++ {
			del[k] = true
		}
	}

	kept := make([]Entity, 0, len(ents))
	for _, e := range ents {
		switch e.Type {
		case "url", "mention":
			for k := e.Offset; k < e.Offset+e.Length && k < len(del); k++ {
				if k >= 0 {
					del[k] = true
				}
			}
		case "text_link":
			// words stay, the link goes
		default:
			kept = append(kept, e)
		}
	}

	// newPos[k] is where unit k lands once the deleted units are gone.
	newPos := make([]int, len(units)+1)
	var out []uint16
	for k, w := range units {
		newPos[k] = len(out)
		if !del[k] {
			out = append(out, w)
		}
	}
	newPos[len(units)] = len(out)

	var res []Entity
	for _, e := range kept {
		start, end := e.Offset, e.Offset+e.Length
		if start < 0 || start >= len(units) {
			continue
		}
		if end > len(units) {
			end = len(units)
		}
		e.Offset, e.Length = newPos[start], newPos[end]-newPos[start]
		if e.Length > 0 {
			res = append(res, e)
		}
	}
	return string(utf16.Decode(out)), res
}
