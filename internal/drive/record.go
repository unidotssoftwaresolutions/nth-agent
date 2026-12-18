package drive

import (
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── THE RECORD OF A CALL ─────────────────────────────────────────────────────────────────────────────────────────────

// keptArgs is the arguments as they are kept: a secret as dots, and any other words without one.
func (d *Desk) keptArgs(args map[string]any) map[string]any {
	if len(args) == 0 {
		return nil
	}
	secret, _ := args["secret"].(bool)
	kept := make(map[string]any, len(args))
	for name, v := range args {
		if words, ok := v.(string); ok {
			if name == "text" && secret {
				v = hidden
			} else {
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

// stepOf is the action as the Recorder would keep it: the address of what stands at its point, and its words for it.
func (d *Desk) stepOf(a *deed, kind, meaning string) {
	a.step = &sessionlog.Step{Kind: kind}
	if a.before == nil || a.before.tree == nil || !a.point {
		return
	}
	at := a.before.tree.AddressAt(a.x, a.y, meaning)
	a.step.Selector, a.step.Unique, a.step.Addressable = d.mask(at.Selector), at.Unique, at.Selector != ""
	a.node = at.Node
	label, noun := "", ""
	if at.Node != nil {
		label, noun = d.mask(at.Node.OwnName()), at.Node.Noun()
	}
	a.step.Instruction = instruction(kind, label, noun)
}

// instruction is the Recorder's own words for a step, when the AI tool gave none.
func instruction(kind, label, noun string) string {
	if kind == "type" {
		if label != "" {
			return "Type into the " + label + " field"
		}
		return "Type into the field"
	}
	verb := "Tap"
	if kind == "longpress" {
		verb = "Long-press"
	}
	switch {
	case label != "" && noun != "":
		return verb + " the " + label + " " + noun
	case label != "":
		return verb + " the " + label
	case noun != "":
		return verb + " the " + noun
	}
	return verb + " the element"
}

// keepRecord writes the call down. It is written after the answer is made and before it is sent.
func (d *Desk) keepRecord(a *deed, said string, ans mcp.Answer) mcp.Answer {
	if d.Log == nil || a == nil || a.p == nil {
		return ans
	}
	e := sessionlog.Entry{At: a.began.UTC(), TookMs: d.Now().Sub(a.began).Milliseconds(), Tool: a.tool, Arguments: d.keptArgs(a.args), OK: !ans.Failed,
		Device: &sessionlog.Device{ID: a.p.ID, Name: a.p.Name(), Android: a.p.OsVersion, Emulator: a.p.Emulator}, Told: a.told}
	if ans.Failed || e.Told == "" {
		e.Told = told(ans)
	}
	if l := a.before; l != nil {
		e.App, e.Activity = l.app, l.activity
		if l.scale.Width > 0 {
			e.Screen = &sessionlog.Size{Width: l.scale.Width, Height: l.scale.Height}
		}
	}
	if a.point {
		e.Point = &sessionlog.Point{X: a.x, Y: a.y}
		e.Element = d.elementOf(a.node)
	}
	if a.step != nil && !ans.Failed {
		a.step.Said = d.mask(clipped(said, 200))
		e.Step = a.step
	}
	if changed, known := a.changed(); known {
		e.ScreenChanged = &changed
	}
	if a.after != nil {
		e.AppAfter = a.after.app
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
