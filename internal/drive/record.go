package drive

import (
	"fmt"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── THE RECORD OF A CALL ─────────────────────────────────────────────────────────────────────────────────────────────

// keptArgs is the arguments as they are kept: a secret as dots, and any other words without one. UNTYPED SAYS THAT THE TEXT WAS TYPED NOWHERE: it
// is dots too, since what it was meant for may never have been read, and a record of what was done loses nothing by it.
func (d *Desk) keptArgs(args map[string]any, untyped bool) map[string]any {
	if len(args) == 0 {
		return nil
	}
	secret, _ := args["secret"].(bool)
	text, _ := args["text"].(string)
	kept := make(map[string]any, len(args))
	for name, v := range args {
		if words, ok := v.(string); ok {
			switch {
			case name == "text" && (secret || (untyped && text != "")):
				v = hidden
			case untyped && len(text) >= 4: // the AI tool's own words for the step may repeat it
				v = d.mask(strings.ReplaceAll(words, text, hidden))
			default:
				v = d.mask(words)
			}
		}
		kept[name] = v
	}
	return kept
}

// elementOf is n as the Recorder reads it, without what was typed into it.
func (d *Desk) elementOf(n *screen.Node) *sessionlog.Element {
	if n == nil {
		return nil
	}
	e := &sessionlog.Element{Class: n.Class, ResourceID: n.ResourceID, ContentDesc: d.mask(n.Desc), Text: d.mask(n.Text), Package: n.Package,
		Clickable: n.Clickable, Enabled: n.Enabled, Scrollable: n.Scrollable, Checkable: n.Checkable, Checked: n.Checked,
		Password: n.Password, Bounds: n.Box.String()}
	if n.Editable() {
		kept := false
		e.Text, e.TextKept = "", &kept
	}
	return e
}

// stepOf is the action as the Recorder would keep it: the address of what it was on, and words for it that a person would use.
func (d *Desk) stepOf(a *deed, kind string) {
	a.step = &sessionlog.Step{Kind: kind}
	if a.before != nil && a.before.Tree != nil && a.point {
		var at screen.Address
		switch {
		case kind == "type" && a.meant != nil:
			at = a.before.Tree.FieldAddress(a.meant)
		case a.meant != nil:
			at = a.before.Tree.AddressOf(a.meant, a.x, a.y)
		default:
			at = a.before.Tree.AddressAt(a.x, a.y)
		}
		if a.step.Selector, a.step.Unique, a.step.Addressable = d.address(at); a.step.Addressable {
			a.step.Texts = a.before.Tree.TextsIn(at.Selector)
		}
		a.step.Anchor, a.step.AnchorSelector, a.step.ByPlace = d.mask(at.Anchor), d.mask(at.AnchorSelector), at.ByPlace
		a.node = at.Node
		if at.Node != nil { // the words name the element the address does
			a.meant = at.Node
		}
	}
	a.step.Instruction, a.step.SaidTaken = d.named(a, map[string]string{"tap": "Tap", "longpress": "Long-press"}[kind], "")
}

// address is at as the log keeps it. ONE THAT HOLDS A SECRET IS NONE: without the secret it finds nothing.
func (d *Desk) address(at screen.Address) (selector string, unique, addressable bool) {
	selector = d.mask(at.Selector)
	return selector, at.Unique, at.Selector != "" && selector == at.Selector
}

// typedOf is stepOf for a text.
func (d *Desk) typedOf(a *deed, text string, secret bool) {
	d.stepOf(a, "type")
	a.step.Secret = secret
	what := "a secret"
	if !secret {
		a.step.Value = d.mask(text)
		what = teststeps.TypedWords(a.step.Value)
	}
	a.step.Instruction, a.step.SaidTaken = d.named(a, "Type "+what+" into", "field")
}

// named is a step's sentence: what is done, and what it is done to as a person would name it. That is its own name or the words on
// it; else the AI tool's own sentence; else what its id says; else what kind of thing it is; else its place. TAKEN SAYS IT IS THE AI TOOL'S
// SENTENCE, so that the log says so and nothing later has to guess it from the words.
func (d *Desk) named(a *deed, does, noun string) (words string, taken bool) {
	n := a.meant
	if n == nil {
		n = &screen.Node{}
	}
	if kind := n.Noun(); kind != "" {
		noun = kind
	}
	called, id := d.mask(n.Called()), d.mask(n.IDWords())
	of := "" // named like others: the words say which, by the text its address finds it by
	if a.step != nil && a.step.Anchor != "" {
		of = " of " + clipped(screen.Readable(a.step.Anchor), 60)
	}
	switch {
	case called != "" && noun != "":
		return does + " the " + teststeps.WithNoun(called, noun) + of, false
	case called != "":
		return does + " " + called + of, false
	case a.said != "":
		return d.mask(clipped(a.said, 200)), true
	case id != "":
		return does + " the " + teststeps.WithNoun(id, noun) + of, false
	case noun == "field" && a.meant == nil:
		return does + " the focused field", false
	case noun != "":
		return does + " the " + noun + of, false
	}
	return fmt.Sprintf("%s the screen at %d,%d", does, a.x, a.y), false
}

// scrolled is a scroll's sentence: the way the person looked, never the way the finger went. Taken, as named's.
func (d *Desk) scrolled(t toward, n *screen.Node, said string) (words string, taken bool) {
	does := "Scroll " + string(t)
	if t.sideways() {
		does += " in"
	}
	name := ""
	if n != nil {
		name = screen.Readable(d.mask(n.OwnName()))
	}
	switch {
	case name != "":
		return does + " the " + teststeps.WithNoun(clipped(name, 60), "list"), false
	case said != "":
		return d.mask(clipped(said, 200)), true
	}
	return does + " the list", false
}

// keepRecord writes the call down, in the log and for test_steps. It is written after the answer is made and before it is sent.
func (d *Desk) keepRecord(a *deed, ans mcp.Answer) mcp.Answer {
	if a == nil || a.p == nil {
		return ans
	}
	device := a.p.on.Logged(a.p.Offerable)
	device.Platform = a.p.on.Platform()
	e := sessionlog.Entry{At: a.began.UTC(), TookMs: d.Now().Sub(a.began).Milliseconds(), Tool: a.tool, Arguments: d.keptArgs(a.args, a.tool == "type" && ans.Failed && !a.touched), OK: !ans.Failed,
		Device: &device, Told: a.told}
	if ans.Failed || e.Told == "" {
		e.Told = told(ans)
	}
	e.Told = d.hide(e.Told)
	if l := a.before; l != nil {
		e.App, e.Activity, e.Question, e.Asks = l.App, l.Activity, l.Question, l.Asks
		if l.Scale.Width > 0 {
			e.Screen = &sessionlog.Size{Width: l.Scale.Width, Height: l.Scale.Height}
		}
	}
	if a.point {
		e.Point = &sessionlog.Point{X: a.x, Y: a.y}
		e.Element = d.elementOf(a.node)
		if a.before != nil && a.before.Tree != nil {
			e.InWebPage = a.node.InWebPage() || (a.tool != "scroll" && a.before.Tree.TouchesWebPage(a.node, a.x, a.y))
		}
	}
	if a.step != nil && !ans.Failed {
		a.step.Said = d.mask(clipped(a.said, 200))
		e.Step = a.step
	}
	if changed, known := a.changed(); known {
		e.ScreenChanged = &changed
	}
	if a.after != nil {
		e.AppAfter = a.after.App
	}
	d.done = append(d.done, e)
	if a.touched || (!ans.Failed && !teststeps.Looks(a.tool)) {
		d.acted(a.p.ID, a.after)
	}
	if d.Log == nil {
		return ans
	}
	if a.watch != nil {
		e.Asked = a.watch.since(a.began)
	}
	if err := d.Log.Add(e); err != nil && !d.logSaid {
		d.logSaid = true
		d.note("the session log cannot be written: %v", err)
		ans.Content = append(ans.Content, mcp.Content{Type: "text", Text: "The log of this session cannot be written on this computer; tell the person."})
	}
	return ans
}

// told is what a person reads of an answer in the log when its tool said nothing shorter: a failure whole, else its first line.
func told(ans mcp.Answer) string {
	for _, c := range ans.Content {
		if c.Type == "text" {
			words := c.Text
			if !ans.Failed {
				words, _, _ = strings.Cut(words, "\n")
			}
			return clipped(strings.TrimSuffix(words, ":"), 400)
		}
	}
	return ""
}
