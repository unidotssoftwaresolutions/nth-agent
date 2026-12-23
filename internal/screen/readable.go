package screen

import (
	"strings"
	"unicode"
)

// ── A TEXT OF THE SCREEN AS IT IS TOLD ───────────────────────────────────────────────────────────────────────────────
//
// An app chooses every word on its screen, and an AI tool reads them among the agent's own. So a text is told between quotation marks that it cannot end
// itself, and without what a person looking at the screen would not see: control characters, those with no shape, and those that turn the direction
// of what follows. THIS IS ABOUT WHAT IS SAID ALONE. An element is found, and its address is made, by the text it really has.

// Readable is a text on one line, as a person sees it.
func Readable(text string) string { return oneLine(strings.Map(seen, text)) }

// ReadableLine is Readable for a line whose spaces mean something, as a log's.
func ReadableLine(line string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' {
			return r
		}
		return seen(r)
	}, line)
}

// Quoted is a text between quotation marks, at most most characters of it. A mark in the text, and a backslash, has a backslash before it.
func Quoted(text string, most int) string { return quoted(clip(Readable(text), most)) }

// seen is r where a person sees it, a space where it only takes room, and nothing where it does not show.
func seen(r rune) rune {
	switch {
	case unicode.IsSpace(r), r == '\u2800': // an empty cell of Braille
		return ' '
	case unicode.Is(unicode.Prepended_Concatenation_Mark, r): // a sign around a number, which some scripts write
		return r
	case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
		return -1
	}
	return r
}
