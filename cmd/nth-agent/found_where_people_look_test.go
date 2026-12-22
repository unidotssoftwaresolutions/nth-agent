package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
)

// FOUND WHERE PEOPLE LOOK. publish/mcp/server.json is this agent's entry in the official MCP Registry, and
// publish-mcp-registry.yml puts it there. The registry takes a version once and never changes it, so what the entry says, what
// starts the workflow and what each of its steps refuses are held here. Every step is run with bash against a stand-in for npm,
// for the registry and for the publisher's download. Nothing here reaches any of them.

const registryWorkflow = "publish-mcp-registry.yml"

func registryEntry(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "publish", "mcp", "server.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entry map[string]any
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatalf("server.json does not parse: %v", err)
	}
	return entry
}

// startedBy is the command an AI tool makes of a package entry: the runtime, its arguments, the package at its version, and the
// package's arguments. Each argument here is positional, which the schema calls "inserted verbatim into the command line".
func startedBy(entry map[string]any) string {
	p := entry["packages"].([]any)[0].(map[string]any)
	words := []string{fmt.Sprint(p["runtimeHint"])}
	add := func(key string) {
		args, _ := p[key].([]any)
		for _, a := range args {
			words = append(words, fmt.Sprint(a.(map[string]any)["value"]))
		}
	}
	add("runtimeArguments")
	words = append(words, fmt.Sprint(p["identifier"], "@", p["version"]))
	add("packageArguments")
	return strings.Join(words, " ")
}

func TestTheRegistryEntryIsThePackagesOwn(t *testing.T) {
	entry, pkg := registryEntry(t), npmPackageJSON(t)
	if entry["name"] != pkg["mcpName"] {
		t.Errorf("server.json is named %v and package.json's mcpName is %v: the registry refuses the entry", entry["name"], pkg["mcpName"])
	}
	// The name a person's AI tool has it under, from mcp setup or from the registry, is one name, under this repository's owner.
	repository := strings.TrimSuffix(strings.TrimPrefix(fmt.Sprint(pkg["repository"].(map[string]any)["url"]), "git+"), ".git")
	owner := strings.Split(strings.TrimPrefix(repository, "https://github.com/"), "/")[0]
	if want := "io.github." + owner + "/" + mcpsetup.Name; entry["name"] != want {
		t.Errorf("server.json is named %v, want %s", entry["name"], want)
	}
	if got := entry["repository"].(map[string]any)["url"]; got != repository {
		t.Errorf("server.json names the repository %v, and package.json %s", got, repository)
	}
	if entry["websiteUrl"] != pkg["homepage"] {
		t.Errorf("server.json's websiteUrl is %v, and package.json's homepage %v", entry["websiteUrl"], pkg["homepage"])
	}
	if packages := entry["packages"].([]any); len(packages) != 1 || entry["remotes"] != nil {
		t.Fatalf("server.json lists %d packages and the remotes %v: it is one npm package, and no hosted server", len(packages), entry["remotes"])
	}
	// WHAT A PERSON'S AI TOOL ENDS UP RUNNING. The version is the placeholder, which the workflow replaces.
	if got, want := startedBy(entry), fmt.Sprintf("npx -y %v@0.0.0 mcp", pkg["name"]); got != want {
		t.Errorf("an AI tool that installs the entry runs %q, want %q", got, want)
	}
	if entry["version"] != "0.0.0" {
		t.Errorf("server.json's version is %v: it stays 0.0.0 in the tree, and the workflow stamps the tag's", entry["version"])
	}
	if keywords, _ := pkg["keywords"].([]any); len(keywords) == 0 || len(keywords) > 10 {
		t.Errorf("package.json has %d keywords, and ten at most are wanted", len(keywords))
	}
}

// ── THE SCHEMA ──────────────────────────────────────────────────────────────────────────────────────────────────────────
//
// The schema's file says nothing of its licence, so no copy of it is kept here. These are its rules for the fields this entry has,
// written out from the version below on 2026-12-22. A field that is not listed is refused, though the schema allows more: list it here,
// with its rule, when the entry gets it. Another schema version is refused until its rules are read.

const schemaRead = "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json"

type rule struct {
	required bool
	most     int            // characters, 0 for no limit
	shape    *regexp.Regexp // the whole value
	object   map[string]rule
	list     map[string]rule // the rule of each item
}

var (
	anURL    = regexp.MustCompile(`^https://[^\s/]+(/\S*)?$`)
	argument = map[string]rule{ // a PositionalArgument with a value
		"type":  {required: true, shape: regexp.MustCompile(`^positional$`)},
		"value": {required: true},
	}
	serverRules = map[string]rule{
		"$schema":     {required: true, shape: regexp.MustCompile("^" + regexp.QuoteMeta(schemaRead) + "$")},
		"name":        {required: true, most: 200, shape: regexp.MustCompile(`^[a-zA-Z0-9.-]+/[a-zA-Z0-9._-]+$`)},
		"title":       {most: 100, shape: regexp.MustCompile(`.`)},
		"description": {required: true, most: 100, shape: regexp.MustCompile(`.`)},
		"websiteUrl":  {shape: anURL},
		"repository":  {object: map[string]rule{"url": {required: true, shape: anURL}, "source": {required: true}}},
		// The registry refuses a range of versions, and "latest" (/registry/versioning).
		"version": {required: true, most: 255, shape: regexp.MustCompile(`^\d+\.\d+\.\d+$`)},
		"packages": {list: map[string]rule{
			"registryType":     {required: true, shape: regexp.MustCompile(`^npm$`)},
			"registryBaseUrl":  {shape: regexp.MustCompile(`^https://registry\.npmjs\.org$`)}, // the only one it takes for npm
			"identifier":       {required: true},
			"version":          {required: true, shape: regexp.MustCompile(`^\d+\.\d+\.\d+$`)},
			"runtimeHint":      {},
			"runtimeArguments": {list: argument},
			"packageArguments": {list: argument},
			"transport":        {required: true, object: map[string]rule{"type": {required: true, shape: regexp.MustCompile(`^stdio$`)}}},
		}},
	}
)

func schemaProblems(at string, value map[string]any, rules map[string]rule) (problems []string) {
	for key := range value {
		if _, known := rules[key]; !known {
			problems = append(problems, at+key+" has no rule here")
		}
	}
	for key, r := range rules {
		v, there := value[key]
		if !there {
			if r.required {
				problems = append(problems, at+key+" is missing")
			}
			continue
		}
		switch {
		case r.object != nil:
			o, ok := v.(map[string]any)
			if !ok {
				problems = append(problems, at+key+" is not an object")
				continue
			}
			problems = append(problems, schemaProblems(at+key+".", o, r.object)...)
		case r.list != nil:
			items, ok := v.([]any)
			if !ok {
				problems = append(problems, at+key+" is not a list")
			}
			for i, item := range items {
				o, ok := item.(map[string]any)
				if !ok {
					problems = append(problems, fmt.Sprintf("%s%s[%d] is not an object", at, key, i))
					continue
				}
				problems = append(problems, schemaProblems(fmt.Sprintf("%s%s[%d].", at, key, i), o, r.list)...)
			}
		default:
			s, ok := v.(string)
			if !ok || r.most > 0 && utf8.RuneCountInString(s) > r.most || r.shape != nil && !r.shape.MatchString(s) {
				problems = append(problems, fmt.Sprintf("%s%s cannot be %v", at, key, v))
			}
		}
	}
	slices.Sort(problems)
	return problems
}

func TestTheRegistryEntryHoldsToTheSchemaItNames(t *testing.T) {
	if problems := schemaProblems("", registryEntry(t), serverRules); len(problems) > 0 {
		t.Fatalf("the registry would refuse server.json:\n  %s", strings.Join(problems, "\n  "))
	}
	// THE READING CAN SAY NO.
	first := func(e map[string]any, key string) map[string]any { return e[key].([]any)[0].(map[string]any) }
	for want, plant := range map[string]func(e map[string]any){
		"description cannot be":                 func(e map[string]any) { e["description"] = strings.Repeat("é", 101) },
		"name is missing":                       func(e map[string]any) { delete(e, "name") },
		"name cannot be":                        func(e map[string]any) { e["name"] = "a/b/c" },
		"$schema cannot be":                     func(e map[string]any) { e["$schema"] = strings.Replace(schemaRead, "2025", "2027", 1) },
		"packages[0].version cannot be":         func(e map[string]any) { first(e, "packages")["version"] = "latest" },
		"packages[0].transport.type is missing": func(e map[string]any) { first(e, "packages")["transport"] = map[string]any{} },
		"packages[0].packageArguments[0].value": func(e map[string]any) { delete(first(first(e, "packages"), "packageArguments"), "value") },
		"repository is not an object":           func(e map[string]any) { e["repository"] = "github" },
		"desciption has no rule here":           func(e map[string]any) { e["desciption"] = "x" },
	} {
		entry := registryEntry(t)
		plant(entry)
		if got := strings.Join(schemaProblems("", entry, serverRules), "\n"); !strings.Contains(got, want) {
			t.Errorf("a planted entry was not refused with %q: %q", want, got)
		}
	}
}

// ── WHO CAN START IT, AND WITH WHAT ─────────────────────────────────────────────────────────────────────────────────────

func TestTheRegistryIsPublishedToByAPersonAndAReviewerAlone(t *testing.T) {
	workflow := workflowText(t, registryWorkflow)

	// Every trigger there is, and not the absence of the ones somebody thought of.
	_, on, found := strings.Cut(workflow, "\non:\n")
	on, _, ended := strings.Cut(on, "\npermissions:")
	if !found || !ended {
		t.Fatal("instrument guard: no `on:` block read")
	}
	var triggers []string
	for _, m := range regexp.MustCompile(`(?m)^  (\w+):`).FindAllStringSubmatch(on, -1) {
		triggers = append(triggers, m[1])
	}
	if !slices.Equal(triggers, []string{"workflow_dispatch"}) {
		t.Errorf("it is started by %q, and only a person may start it", triggers)
	}
	for _, input := range []string{"tag", "confirm_name"} {
		if !regexp.MustCompile(`(?m)^      ` + input + `:\n        description: .+\n        required: true$`).MatchString(on) {
			t.Errorf("the person is not asked for %s", input)
		}
	}

	jobs := jobBlocks(t, registryWorkflow)
	if len(jobs) != 1 || !inTheEnviroment.MatchString(jobs[0].text) || !mintsAnIDToken.MatchString(jobs[0].text) {
		t.Fatalf("%d jobs, and the one that publishes must run in the npm-publish environment with id-token: write", len(jobs))
	}
	if regexp.MustCompile(`\bsecrets\b|github\.token|GITHUB_TOKEN`).MatchString(jobs[0].text) {
		t.Error("the job reads a stored secret or the repository's token: the registry needs neither")
	}
	if !strings.Contains(jobs[0].text, "          ref: refs/tags/${{ inputs.tag }}\n          persist-credentials: false\n") {
		t.Error("the job does not check out the tag's own tree")
	}
	// The real addresses, which the test below replaces, and the publisher's one version.
	for _, line := range []string{"NPM_REGISTRY: https://registry.npmjs.org", "MCP_REGISTRY: https://registry.modelcontextprotocol.io",
		"MCP_PUBLISHER_RELEASES: https://github.com/modelcontextprotocol/registry/releases/download", "MCP_PUBLISHER_VERSION: v1.8.1"} {
		if !strings.Contains(jobs[0].text, "\n      "+line+"\n") {
			t.Errorf("the job's env does not hold %q", line)
		}
	}
	// Whatever comes after the question is left out when the registry has the version.
	asked := false
	for _, step := range jobs[0].steps {
		if asked && !strings.Contains(step, "        if: steps.registry.outputs.there == 'false'\n") {
			t.Errorf("a step runs for a version the registry already has:\n%s", step)
		}
		asked = asked || strings.Contains(step, "        id: registry\n")
	}
	if !asked {
		t.Error("nothing asks the registry whether it has the version")
	}
}

// ── EVERY STEP, RUN ─────────────────────────────────────────────────────────────────────────────────────────────────────

// registries is npm, the MCP Registry and the publisher's download page on this computer.
type registries struct {
	*httptest.Server
	npmStatus  int
	npmMcpName string
	npmVersion string
	listed     []map[string]any // what the registry has, newest last
	keeps      bool             // whether a publish is shown afterwards
	down       bool
	archive    []byte
	bundle     []byte
	published  []map[string]any
	did        []string
}

func newRegistries(t *testing.T, version string) *registries {
	t.Helper()
	// The publisher: it says what it was asked, and gives server.json to the stand-in. "refuses" in the folder makes validate fail.
	program := `#!/bin/sh
set -e
curl --fail --silent --data-binary "$*" "$MCP_REGISTRY/did"
case "$1" in
validate) if [ -f "$RUNNER_TEMP/refuses" ]; then echo "validation failed" >&2; exit 1; fi ;;
publish) curl --fail --silent --data-binary @server.json "$MCP_REGISTRY/publish" ;;
esac
`
	var packed bytes.Buffer
	zipped := gzip.NewWriter(&packed)
	archive := tar.NewWriter(zipped)
	if err := archive.WriteHeader(&tar.Header{Name: "mcp-publisher", Mode: 0o755, Size: int64(len(program))}); err != nil {
		t.Fatal(err)
	}
	_, _ = archive.Write([]byte(program))
	_ = archive.Close()
	_ = zipped.Close()

	name := fmt.Sprint(npmPackageJSON(t)["mcpName"])
	s := &registries{npmStatus: 200, npmMcpName: name, npmVersion: version, keeps: true, archive: packed.Bytes(), bundle: packed.Bytes()}
	// Another server whose name holds ours, and an older version of ours.
	s.listed = []map[string]any{{"name": name + "-two", "version": version}, {"name": name, "version": "0.0.1"}}
	answer := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux := http.NewServeMux()
	mux.HandleFunc("GET /npm/{name}/{version}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") != npmPackageJSON(t)["name"] || r.PathValue("version") != version {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(s.npmStatus)
		answer(w, map[string]any{"version": s.npmVersion, "mcpName": s.npmMcpName})
	})
	// One entry a page, so that the cursor is followed.
	mux.HandleFunc("GET /mcp/v0.1/servers", func(w http.ResponseWriter, r *http.Request) {
		if s.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var found []map[string]any
		for _, e := range s.listed {
			if strings.Contains(fmt.Sprint(e["name"]), r.FormValue("search")) {
				found = append(found, e)
			}
		}
		page := 0
		_, _ = fmt.Sscanf(r.FormValue("cursor"), "page %d", &page)
		servers, metadata := []any{}, map[string]any{"count": 0}
		if page < len(found) {
			servers = append(servers, map[string]any{"server": found[page], "_meta": map[string]any{}})
			metadata["count"] = 1
		}
		if page+1 < len(found) {
			metadata["nextCursor"] = fmt.Sprintf("page %d", page+1)
		}
		answer(w, map[string]any{"servers": servers, "metadata": metadata})
	})
	mux.HandleFunc("POST /mcp/publish", func(w http.ResponseWriter, r *http.Request) {
		var entry map[string]any
		if err := json.NewDecoder(r.Body).Decode(&entry); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.published = append(s.published, entry)
		if s.keeps {
			s.listed = append(s.listed, entry)
		}
	})
	mux.HandleFunc("POST /mcp/did", func(_ http.ResponseWriter, r *http.Request) {
		said, _ := io.ReadAll(r.Body)
		s.did = append(s.did, string(said))
	})
	mux.HandleFunc("GET /releases/v1.8.1/mcp-publisher_linux_amd64.tar.gz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(s.archive) })
	mux.HandleFunc("GET /releases/v1.8.1/mcp-publisher_linux_amd64.tar.gz.sigstore.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(s.bundle) })
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// runRegistryWorkflow runs the workflow's scripts in order as the runner does: a failed step ends it, and after the question a step
// runs only when the registry has not got the version.
func runRegistryWorkflow(t *testing.T, s *registries, tag, typed string, change func(work, temp string)) (string, error) {
	t.Helper()
	needTools(t, "bash", "curl", "jq", "tar", "cmp", "seq")
	work, temp, bin := t.TempDir(), t.TempDir(), t.TempDir()
	entry, err := os.ReadFile(filepath.Join(repoRoot(t), "publish", "mcp", "server.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(work, "publish", "mcp", "server.json"), entry, 0o644)
	// cosign's stand-in takes a file whose bundle is the same bytes, asked for as the registry's page asks. sleep does not wait.
	writeFile(t, filepath.Join(bin, "cosign"), []byte(`#!/bin/sh
[ "$*" = "verify-blob --bundle mcp-publisher_linux_amd64.tar.gz.sigstore.json --certificate-identity https://github.com/modelcontextprotocol/registry/.github/workflows/release.yml@refs/tags/v1.8.1 --certificate-oidc-issuer https://token.actions.githubusercontent.com mcp-publisher_linux_amd64.tar.gz" ] || { echo "cosign: $*" >&2; exit 2; }
cmp -s "$3" "$8" || { echo "cosign: the signature is not of this file" >&2; exit 1; }
`), 0o755)
	writeFile(t, filepath.Join(bin, "sleep"), []byte("#!/bin/sh\n"), 0o755)
	if change != nil {
		change(work, temp)
	}
	output := filepath.Join(temp, "github-output")
	env := append(jobEnv(t, registryWorkflow, map[string]string{"inputs.tag": tag, "inputs.confirm_name": typed}),
		"NPM_REGISTRY="+s.URL+"/npm", "MCP_REGISTRY="+s.URL+"/mcp", "MCP_PUBLISHER_RELEASES="+s.URL+"/releases",
		"RUNNER_TEMP="+temp, "GITHUB_OUTPUT="+output, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "NO_PROXY=127.0.0.1")
	var all strings.Builder
	ran := 0
	for _, job := range readJobs(registryWorkflow, workflowText(t, registryWorkflow)) {
		for _, step := range job.steps {
			if step.script == "" {
				continue // an action
			}
			if said, _ := os.ReadFile(output); strings.Contains(string(said), "there=true") {
				break
			}
			ran++
			out, err := runStep(t, step.script, work, env...)
			all.WriteString("── " + step.name + "\n" + out)
			if err != nil {
				return all.String(), err
			}
		}
	}
	if ran < 4 { // the four up to the question run every time
		t.Fatalf("instrument guard: %d scripts ran", ran)
	}
	return all.String(), nil
}

func TestTheRegistryWorkflowPublishesTheTagsEntryOnce(t *testing.T) {
	name, pkg := fmt.Sprint(registryEntry(t)["name"]), npmPackageJSON(t)["name"]
	s := newRegistries(t, "9.8.7")
	out, err := runRegistryWorkflow(t, s, "v9.8.7", name, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := []string{"login github-oidc", "validate", "publish"}; !slices.Equal(s.did, want) {
		t.Errorf("the publisher was asked %q, want %q", s.did, want)
	}
	if len(s.published) != 1 {
		t.Fatalf("%d entries published\n%s", len(s.published), out)
	}
	if got, want := startedBy(s.published[0]), fmt.Sprintf("npx -y %v@9.8.7 mcp", pkg); got != want || s.published[0]["version"] != "9.8.7" {
		t.Errorf("the entry is version %v and starts %q, want %q", s.published[0]["version"], got, want)
	}
	if problems := schemaProblems("", s.published[0], serverRules); len(problems) > 0 {
		t.Errorf("the stamped entry: %q", problems)
	}

	// AGAIN, for the same tag: it says so, ends green, and asks the publisher nothing.
	s.did = nil
	out, err = runRegistryWorkflow(t, s, "v9.8.7", name, nil)
	if err != nil || len(s.did) != 0 || len(s.published) != 1 || !strings.Contains(out, "The registry already has "+name+" 9.8.7.") {
		t.Errorf("a second run: %v, the publisher was asked %q\n%s", err, s.did, out)
	}
}

func TestTheRegistryWorkflowRefuses(t *testing.T) {
	name := fmt.Sprint(registryEntry(t)["name"])
	for _, c := range []struct {
		what, tag, typed, says string
		set                    func(s *registries)
		change                 func(work, temp string)
		published              int
	}{
		{what: "another name typed", typed: "nthcase-phone", says: "you typed 'nthcase-phone'"},
		{what: "a tag that is no release", tag: "main", says: "is not a release tag"},
		{what: "a tag that holds a command", tag: `v9.8.7"; echo planted; "`, says: "is not a release tag"},
		{what: "a tag from before the entry", says: "It was released before", change: func(work, _ string) {
			_ = os.Remove(filepath.Join(work, "publish", "mcp", "server.json"))
		}},
		{what: "a version typed into the tree", says: "does not hold 0.0.0", change: func(work, _ string) {
			path := filepath.Join(work, "publish", "mcp", "server.json")
			held, _ := os.ReadFile(path)
			_ = os.WriteFile(path, bytes.Replace(held, []byte(`"0.0.0"`), []byte(`"9.8.7"`), 1), 0o644)
		}},
		{what: "a version npm does not serve", tag: "v9.8.8", says: "npm does not serve"},
		{what: "npm out of order", says: "npm answered 503", set: func(s *registries) { s.npmStatus = 503 }},
		{what: "npm answering with another version", says: "answered with version '1.0.0'", set: func(s *registries) { s.npmVersion = "1.0.0" }},
		{what: "a package with another mcpName", says: "has the mcpName 'io.github.other/x'", set: func(s *registries) { s.npmMcpName = "io.github.other/x" }},
		{what: "a package with no mcpName", says: "has the mcpName ''", set: func(s *registries) { s.npmMcpName = "" }},
		{what: "the registry out of order", says: "502", set: func(s *registries) { s.down = true }},
		{what: "a publisher that is not the signed one", says: "the signature is not of this file", set: func(s *registries) { s.bundle = []byte("another") }},
		{what: "an entry the publisher finds wrong", says: "validation failed", change: func(_, temp string) {
			_ = os.WriteFile(filepath.Join(temp, "refuses"), nil, 0o600)
		}},
		{what: "a publish the registry does not show", says: "the registry does not show", set: func(s *registries) { s.keeps = false }, published: 1},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			s := newRegistries(t, "9.8.7")
			if c.set != nil {
				c.set(s)
			}
			tag, typed := "v9.8.7", name
			if c.tag != "" {
				tag = c.tag
			}
			if c.typed != "" {
				typed = c.typed
			}
			out, err := runRegistryWorkflow(t, s, tag, typed, c.change)
			if err == nil || !strings.Contains(out, c.says) || strings.Contains(out, "\nplanted") {
				t.Errorf("want a refusal that says %q, got %v:\n%s", c.says, err, out)
			}
			if len(s.published) != c.published {
				t.Errorf("%d entries published, want %d", len(s.published), c.published)
			}
		})
	}
}
