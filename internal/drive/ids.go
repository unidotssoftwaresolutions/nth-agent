package drive

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// ── WHAT A PERSON'S OWN DEVICE IS CALLED ─────────────────────────────────────────────────────────────────────────────
//
// A DEVICE'S OWN ID IS NOT GIVEN TO AN AI TOOL: it stays the same for as long as the device lives, and would go to whoever runs the AI tool's model.
// The AI tool is given one that is made from it, the same every time, so what it or a person noted down goes on to mean the same device. The own one
// works wherever an id is asked for (Driver.IDOf), and is taken out of every text on its way to the AI tool (Driver.Hide).

// IDFor is the id of the device of that kind whose own is own.
func IDFor(kind, own string) string {
	sum := sha256.Sum256([]byte(own))
	return kind + "-" + hex.EncodeToString(sum[:4])
}

const (
	aloneBelow = 8 // an own id shorter than this is in half the numbers of a screen, and is taken out only where it stands alone
	cutFrom    = 4 // so much of an own id, right before the "…" of a text that was cut, is taken for the beginning of it
)

// Hide is text with id wherever own stands, in capitals or not, and where a text was cut within it.
func Hide(text, own, id string) string {
	if own == "" || own == id {
		return text
	}
	find := regexp.QuoteMeta(own)
	if len(own) < aloneBelow {
		find = `\b` + find + `\b`
	}
	text = regexp.MustCompile(`(?i)`+find).ReplaceAllLiteralString(text, id)
	parts := strings.Split(text, "…")
	for i, part := range parts[:len(parts)-1] {
		for n := len(own) - 1; n >= cutFrom; n-- {
			if at := len(part) - n; at >= 0 && strings.EqualFold(part[at:], own[:n]) {
				parts[i] = part[:at] + id
				break
			}
		}
	}
	return strings.Join(parts, "…")
}
