package netcap

import (
	"regexp"
	"strings"
)

// ── A TEXT INSIDE A TEXT, READ TO A FIXED NUMBER OF LEVELS ──────────────────────────────────────────────────────────
//
// HarRedactor.Levels, ported (0.11.1). One count over every way a text is read inside another: the body, the header or the address as it came is level 0, and
// what a JSON string says and what a pair's value says once it is decoded are each one level more. Levels 1 to mostLevels are read. A value one level deeper
// is replaced whole by the mask when it holds a text that would have to be read (JSON, a pair, or another encoding), and is a plain word otherwise. So
// what is written into the record is never many times longer than what came. The runner holds the same rules and the same numbers, and the shared vectors
// hold both: the cases whose names begin with level-, part-name- and encoded-.

const (
	// mostLevels is how many levels of a text inside a text are read: HarRedactor.MostLevels.
	mostLevels = 4
	// mostDecoded is how much encoded text is decoded for one text, as a multiple of its length: HarRedactor.MostDecoded. A value inside another value is
	// read on its own too, so a text made of nothing else would cost the square of its size. Past this a value is masked unread. The runner counts
	// characters and this side bytes, which only a text made to reach the bound can tell apart.
	mostDecoded = 8
)

// depth is where the text being masked stands: how many texts it was read out of, and what is left of the decoding the outermost one may cost.
type depth struct {
	level int
	left  *int
}

// depthOf is the depth of a text as it came.
func depthOf(text string) depth {
	left := mostDecoded * len(text)
	return depth{0, &left}
}

func (d depth) deeper() depth { return depth{d.level + 1, d.left} }

// mayDecode says whether so many bytes more may be decoded, and counts them.
func (d depth) mayDecode(bytes int) bool {
	*d.left -= bytes
	return *d.left >= 0
}

// holdsAText says whether a string is a text of its own to read: JSON, or something with a pair in it.
func holdsAText(value string) bool {
	return strings.Contains(value, "=") || startsJSON(strings.TrimLeftFunc(value, isNetSpace))
}

func startsJSON(text string) bool { return text != "" && (text[0] == '{' || text[0] == '[') }

// maskedWithin is HarRedactor.MaskedWithin: what a string says, masked: the JSON it is, or the pairs in it. It reports whether anything changed.
func maskedWithin(value string, d depth) (string, bool) {
	if !holdsAText(value) {
		return value, false
	}
	if d.level >= mostLevels {
		return Mask, true // too deep to read, and never passed on unread
	}
	within := maskJSONFieldsAt(value, d.deeper())
	if strings.Contains(within, "=") {
		within = maskPairsAt(within, readingOf(within), d.deeper())
	}
	return within, within != value
}

// pairScan remembers where a scan for a value's end came to, so that it is not made again from each pair inside that value: HarRedactor.PairScan. A value starts
// right after its =, and the earlier scan passed through that byte as it passes through every one.
type pairScan struct {
	known [4]struct{ from, to int }
	made  [4]bool
}

func (s *pairScan) end(kind, start int, scan func(start int) int) int {
	if s == nil {
		return scan(start)
	}
	if k := s.known[kind]; s.made[kind] && start >= k.from && start <= k.to {
		return k.to
	}
	end := scan(start)
	s.known[kind], s.made[kind] = struct{ from, to int }{start, end}, true
	return end
}

// marks is where an address's query and fragment start; the text's end for one it does not have, and in any other reading.
func marks(text string, reading pairReading) (query, fragment int) {
	if reading != readAsAddress {
		return len(text), len(text)
	}
	fragment = indexFrom(text, 0, "#")
	if i := strings.IndexByte(text[:fragment], '?'); i >= 0 {
		return i, fragment
	}
	return fragment, fragment // no query: the path runs to the fragment
}

// maskEncodedValues is HarRedactor.MaskEncodedValues: the encoded value of every pair in text, read once it is decoded. It runs after the held pairs are
// masked. A pair may stand inside another pair's value (`continue=/p?state=…`), so the values still open are kept in a stack and read as each ends, the
// inner before the outer. An inner value is read on its own only when it starts a text of its own (startsAText): the outer value's reading finds every
// other pair in it.
func maskEncodedValues(text string, reading pairReading, d depth) string {
	if !strings.Contains(text, "%") {
		return text
	}
	type value struct{ start, end int } // where it starts in out, and where it ends in text
	var open []value
	out := make([]byte, 0, len(text))
	copied := 0
	copyTo := func(end int) {
		out = append(out, text[copied:end]...)
		copied = end
	}
	closeTo := func(end int) {
		for len(open) > 0 && open[len(open)-1].end <= end {
			last := open[len(open)-1]
			open = open[:len(open)-1]
			copyTo(last.end)
			if masked, changed := maskedOnceDecoded(string(out[last.start:]), d); changed {
				out = append(out[:last.start], masked...)
			}
		}
	}
	query, fragment := marks(text, reading)
	scan := &pairScan{}
	percent := -1
	for at := 0; ; {
		closeTo(at)
		if at >= len(text) {
			break
		}
		nameStart, isLead := pairLead(text, at, reading)
		if !isLead {
			at++
			continue
		}
		nameEnd, isPair := pairName(text, nameStart)
		if !isPair {
			at++
			continue
		}
		at = nameEnd + 1 // no pair starts inside a name
		closeTo(at)
		from, to := heldValue(text, at, reading, query, fragment, scan)
		if len(open) > 0 {
			to = min(to, open[len(open)-1].end)
		}
		if percent < from {
			percent = indexFrom(text, from, "%")
		}
		if percent >= to || (len(open) > 0 && !startsAText(text[from:to])) {
			continue
		}
		copyTo(from)
		open = append(open, value{len(out), to})
		at = from
	}
	copyTo(len(text))
	return string(out)
}

// startsAText says whether a value that stands inside another pair's value reads differently on its own: it starts JSON, an address or a pair, or is encoded
// twice. It is asked of its start, up to the next place a pair may start, so no byte is asked twice.
func startsAText(value string) bool {
	next := indexFrom(value, 0, "?&#;")
	if next == 0 && value != "" {
		return value[0] == '?'
	}
	start := strings.TrimLeftFunc(formDecoded(value[:next]), isNetSpace)
	if startsJSON(start) || addressShape.MatchString(start) || isEncoded(start) {
		return true
	}
	_, isPair := pairName(start, 0)
	return isPair
}

// maskedOnceDecoded is a pair's value decoded as a server reads it, masked by every rule a text is masked by, and written back encoded. A value in which nothing
// changed keeps every byte as it came. It reports whether anything changed.
func maskedOnceDecoded(value string, d depth) (string, bool) {
	if !strings.Contains(value, "%") {
		return value, false
	}
	if !d.mayDecode(len(value)) {
		return Mask, true
	}
	decoded := formDecoded(value)
	masked := decoded
	switch {
	case holdsAText(decoded):
		masked, _ = maskedWithin(decoded, d)
	case !isEncoded(decoded):
	case d.level >= mostLevels:
		masked = Mask
	default:
		masked, _ = maskedOnceDecoded(decoded, d.deeper())
	}
	masked = applyHeuristics(secretReference.ReplaceAllLiteralString(masked, Mask))
	if masked == decoded {
		return value, false
	}
	return encoded(masked, strings.Contains(value, "+")), true
}

// isEncoded says whether a text still holds an escape that decodes.
func isEncoded(text string) bool { return percentDecoded(text) != text }

// encoded is a masked value written back percent-encoded, a space as the value wrote it. The mask stays as it is written everywhere else, so that a reader sees
// it and a second pass finds it.
func encoded(masked string, plusIsASpace bool) string {
	var b strings.Builder
	b.Grow(len(masked))
	for at := 0; at < len(masked); {
		if strings.HasPrefix(masked[at:], Mask) {
			b.WriteString(Mask)
			at += len(Mask)
			continue
		}
		switch c := masked[at]; {
		case isASCIILetterOrDigit(c) || c == '-' || c == '_' || c == '.' || c == '~':
			b.WriteByte(c)
		case c == ' ' && plusIsASpace:
			b.WriteByte('+')
		default:
			const hex = "0123456789ABCDEF"
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
		at++
	}
	return b.String()
}

// ── A PART'S NAME ────────────────────────────────────────────────────────────────────────────────────────────────────

// partParameter is one parameter of a header: its name, and its value in quotation marks or up to the next ;. Each is read whole, so a name= inside a quoted
// file name is no name.
var partParameter = regexp.MustCompile(`;[ \t]*([^` + netSpace + `=;"]+)[ \t]*=[ \t]*("(?:[^"\\]|\\.)*"|[^;]*)`)

// namesACredential is HarRedactor.NamesACredential: whether the parameters of a part's Content-Disposition name a credential, by `name="…"`, `name=…` or
// `name*=charset'language'…`, in any letter case and with spaces around the = or none. A part with more names than one is held when any of them is one.
func namesACredential(parameters string) bool {
	for _, m := range partParameter.FindAllStringSubmatch(parameters, -1) {
		value := strings.Trim(m[2], " \t\"")
		switch {
		case strings.EqualFold(m[1], "name*"):
			value = percentDecoded(value[strings.LastIndexByte(value, '\'')+1:])
		case !strings.EqualFold(m[1], "name"):
			continue
		}
		if nameSensitive(value) {
			return true
		}
	}
	return false
}
