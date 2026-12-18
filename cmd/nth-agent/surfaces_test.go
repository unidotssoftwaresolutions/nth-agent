package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TWO SURFACES, ONE KEY — the seal that compares the two mouths of this product.
//
// MEASURED ON A PERSON, 2026-09-03. The operator followed this agent's own documentation to set a BrowserStack
// access key. It failed three times, and the third failure was that he typed HIS COMPUTER'S LOGIN PASSWORD into
// what looked like a password prompt and was not one — a bare `read -rs`, which prints nothing and leaves the
// cursor on an empty line. Nothing was lost (the agent was never started, and `read -rs` input does not reach
// the history file), but had he started it, his machine password would have gone to BrowserStack as an access
// key.
//
// THE DEFECT UNDERNEATH WAS THAT NOTHING COMPARED THE TWO SURFACES. The usage text argued, correctly, that
// `--browserstack-key` puts the value in argv and that an inline `NTH_AGENT_BROWSERSTACK_KEY=…` writes it into
// the shell's history file, and said in as many words that *"prefer the variable" on its own would be poor
// advice*. The README showed exactly that discouraged form, and its flags table said exactly that discouraged
// sentence. **A customer meets the README first.** This file is what stops them disagreeing again.
//
// ⚠️ AND IT IS KEYED ON COMMANDS, NEVER ON THE PROSE AROUND THEM. This programme has met the seal-reads-prose
// shape three times, and the last one made a seal VACUOUS rather than red: a paragraph explaining why a form is
// discouraged necessarily CONTAINS the discouraged form, so a seal that greps the page finds its own
// explanation and is satisfied by it. The rule below is structural on both surfaces — see commandLinesIn.

// The tokens a shell would execute. A LINE THAT STARTS WITH ONE OF THESE IS A COMMAND; a sentence does not
// start with `printf`, and the prose on both surfaces starts with words, backticks or bold markers.
var shellVerbs = []string{"printf ", "read ", "export ", "nth-agent ", "npx "}

// The environment variables whose value is a SECRET. The username and the build id are neither, and are set the
// ordinary way on both surfaces on purpose — a seal that dragged them in would be arguing about the wrong thing.
var secretVars = []string{"NTH_AGENT_BROWSERSTACK_KEY", "NTH_AGENT_TOKEN"}

// commandLinesIn extracts what a surface presents AS A COMMAND, and nothing it presents as prose.
//
// THE TWO SURFACES ARE DIFFERENT MEDIA AND THE RULE IS THE SAME SHAPE ON EACH:
//
//   - Markdown: the line must be inside a fenced block. That is Markdown's own way of saying "this is a command
//     and not a sentence", so the separation is the document's, not this test's guesswork.
//   - the usage text: there are no fences, so the line must simply BEGIN with a shell verb. Prose in that text
//     is sentences and wraps mid-sentence; it never opens a line with `printf`.
//
// THE CONTENT IS A PARAMETER, not a path this function goes and reads — the idiom this suite already relies on
// (see verbsIn in readme_test.go: "six slices in this register broke on a census whose input could not be
// substituted"). The guard below feeds it planted text whose right answer differs from the real one.
func commandLinesIn(content string, fenced bool) []string {
	var commands []string
	inFence := false
	for _, line := range strings.Split(content, "\n") {
		if fenced && strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if fenced && !inFence {
			continue
		}
		trimmed := strings.TrimSpace(line)
		for _, verb := range shellVerbs {
			if strings.HasPrefix(trimmed, verb) {
				commands = append(commands, strings.Join(strings.Fields(trimmed), " "))
				break
			}
		}
	}
	return commands
}

// credentialCommandsIn narrows those to the ones that set a secret — the population the two surfaces must agree
// about, and the only one this seal has an opinion on.
func credentialCommandsIn(content string, fenced bool) []string {
	var out []string
	for _, command := range commandLinesIn(content, fenced) {
		for _, variable := range secretVars {
			if strings.Contains(command, variable) {
				out = append(out, command)
				break
			}
		}
	}
	return out
}

// surface is one mouth of this product, named so a failure can say WHICH one disagrees.
type surface struct {
	name    string
	content string
	fenced  bool
}

func surfaces(t *testing.T) []surface {
	t.Helper()
	root := repoRoot(t)
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	usageSource, err := os.ReadFile(filepath.Join(root, "cmd", "nth-agent", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	return []surface{
		{name: "README.md", content: string(readme), fenced: true},
		{name: "the --help usage text (cmd/nth-agent/main.go)", content: usageBlockOf(string(usageSource)), fenced: false},
	}
}

// usageBlockOf is the printed usage text and only that — the raw string literal a customer sees, not the Go file
// around it. Without this, a comment in main.go explaining the form would be read as if it were the form.
func usageBlockOf(source string) string {
	const opener = "const usageTemplate = `"
	start := strings.Index(source, opener)
	if start < 0 {
		return ""
	}
	rest := source[start+len(opener):]
	if end := strings.Index(rest, "`"); end >= 0 {
		return rest[:end]
	}
	return rest
}

// ── NOBODY IS TOLD TO SET A SECRET IN A SHELL ────────────────────────────────────────────────────────────────
//
// AMENDED (AN_AGENT_ANYONE_CAN_SET_UP): `connect` and `upload` ask for the secret themselves, in the terminal, without
// showing what is typed (internal/ui, AskSecret). WAS: both surfaces taught one long `printf … && read -rs … && export …`
// line, and five seals held the two copies to each other and to the warnings the form needed. A line nobody is given
// cannot be pasted wrong, and the whole first account above was a person meeting that line. So the rule is simpler:
// neither surface shows a command that sets a secret, in any form.
func TestNoSurfaceTellsAPersonToSetASecretInAShell(t *testing.T) {
	for _, s := range surfaces(t) {
		if strings.TrimSpace(s.content) == "" {
			t.Fatalf("instrument guard: %s read as nothing", s.name)
		}
		if commands := credentialCommandsIn(s.content, s.fenced); len(commands) != 0 {
			t.Errorf("%s shows a command that sets a secret:\n    %s\nThe agent asks for it, hidden, in the terminal",
				s.name, strings.Join(commands, "\n    "))
		}
		for _, form := range []string{"read -rs", "Read-Host"} {
			if strings.Contains(s.content, form) {
				t.Errorf("%s still teaches %q", s.name, form)
			}
		}
	}
}

// …and the README says that the agent asks, for each of the two secrets: a page that only stopped showing the line would
// leave a person with no way to give one.
func TestTheReadmeSaysTheAgentAsksForEachSecret(t *testing.T) {
	customer, _, _ := strings.Cut(readmeText(t), readmeBoundary)
	for _, said := range []string{"**It asks for the token.**", "**It asks for the access key**", "does not show what you type"} {
		if !strings.Contains(fold(customer), said) {
			t.Errorf("the README does not say %q", said)
		}
	}
}

// ── THE REASON must survive a later simplification ───────────────────────────────────────────────────────────
//
// AMENDED (AN_AGENT_ANYONE_CAN_SET_UP): held on the README alone, where --help's security text moved word for word. It is
// there twice, in the section about connect and in "Every option, in full", and each says the whole of it.
func TestTheSecurityArgumentSurvivesInTheReadme(t *testing.T) {
	// BOTH EXPOSURES, BY THEIR EFFECTS rather than by a phrase, so a rewording cannot quietly drop one. This
	// reads prose ON PURPOSE and it is the one place that is right: the claim here is that an ARGUMENT is
	// PRESENT, not that a command matches it.
	required := []struct{ what, needle string }{
		{"the argv exposure", "ps"},
		{"the history-file exposure", "HISTORY FILE"},
		{"the refusal of 'prefer the variable' as a complete answer", "on its own would be poor advice"},
	}
	reference := fold(readmeSection(t, "## Every option, in full"))
	elsewhere := strings.Replace(fold(readmeText(t)), reference, "", 1)
	for name, text := range map[string]string{"the README's option reference": reference, "the README's connect section": elsewhere} {
		for _, r := range required {
			if !strings.Contains(text, r.needle) {
				t.Errorf("%s no longer states %s: a later simplification must not delete the reason", name, r.what)
			}
		}
	}
}

// ── THE ONE SHELL FORM LEFT, which a maintainer runs and no customer sees ────────────────────────────────────
//
// `go test` has no terminal to ask at, so the live test's instructions keep the form. It stays as safe as it was made: it
// names what it asks for, it exports on the same line as the read, and it says to paste the line alone (2026-09-03: a
// bare `read -rs` was taken for a machine's password prompt, and a two-line paste gave the second line as the key).
func TestTheFormInTheLiveTestNamesWhatItAsksForAndIsOneLine(t *testing.T) {
	body, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "browserstack", "live_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, line := range strings.Split(string(body), "\n") {
		command := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "//"))
		if !strings.HasPrefix(command, "printf ") || !strings.Contains(command, "read -rs") {
			continue
		}
		found++
		if !strings.HasPrefix(command, "printf '") || !strings.Contains(command, ": ' &&") ||
			!strings.Contains(command, "export ") || !strings.Contains(command, "# paste this line ALONE") {
			t.Errorf("the live test's form lost a part that keeps it safe:\n    %s", command)
		}
	}
	if found != 1 {
		t.Fatalf("instrument guard: found %d of the one form the live test shows", found)
	}
}

// ── THE GUARD: the extractor must be able to get a DIFFERENT answer, or it is not measuring anything ─────────

func TestTheCommandWalkReadsCommandsAndNotTheProseAroundThem(t *testing.T) {
	planted := "" +
		"Some prose that mentions export NTH_AGENT_TOKEN=secret in the middle of a sentence.\n" +
		"export NTH_AGENT_TOKEN=this-one-is-a-command\n" +
		"```\n" +
		"export NTH_AGENT_BROWSERSTACK_KEY=inside-a-fence\n" +
		"```\n" +
		"printf 'x' && read -rs NTH_AGENT_TOKEN\n"

	// Fenced (Markdown): ONLY the line inside the fence counts.
	fenced := credentialCommandsIn(planted, true)
	if len(fenced) != 1 || !strings.Contains(fenced[0], "inside-a-fence") {
		t.Fatalf("on a Markdown surface only fenced lines are commands, got %v", fenced)
	}
	// Unfenced (the usage text): every line that OPENS with a shell verb counts — three here, because without
	// fences the ``` markers are themselves just prose that opens with no verb — and the SENTENCE does not,
	// even though it contains the discouraged form verbatim. THAT IS THE WHOLE POINT: a paragraph explaining
	// why a form is discouraged contains the form, and this walk must be neither satisfied nor reddened by it.
	//
	// ⚠️ THE FIRST VERSION OF THIS GUARD EXPECTED 2 AND THE WALK WAS RIGHT. Kept as three because the count is
	// the cheap half; the assertion below is the one that matters.
	plain := credentialCommandsIn(planted, false)
	if len(plain) != 3 {
		t.Fatalf("a sentence CONTAINING a command is prose and must not be counted; a line STARTING with one "+
			"is a command and must be. got %v", plain)
	}
	for _, command := range plain {
		if strings.HasPrefix(command, "Some prose") {
			t.Fatalf("the walk read a sentence as a command: %q", command)
		}
	}
}
