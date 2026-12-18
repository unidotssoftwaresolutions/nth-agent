package farm_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/farm"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS: workspacePlatforms is read off both answers, a word this agent does not know
// is passed over, and nothing that can stand in the field fails the call it came with.
func TestWhatTheWorkspaceTestsIsReadOffBothAnswers(t *testing.T) {
	droid, apple := inventory.Android, inventory.IOS
	for field, want := range map[string][]inventory.Platform{
		``:                                 nil,
		`"workspacePlatforms":null`:        nil,
		`"workspacePlatforms":[]`:          nil,
		`"workspacePlatforms":["android"]`: {droid},
		`"workspacePlatforms":["ios","android","ios"]`:                 {droid, apple},
		`"workspacePlatforms":["web",7,null,{"a":1},"ios"]`:            {apple},
		`"workspacePlatforms":["Android","tv"]`:                        nil,
		`"workspacePlatforms":"android"`:                               nil,
		`"workspacePlatforms":{"android":true}`:                        nil,
		`"workspacePlatforms":["android"],"aFieldFromAFarmToCome":[1]`: {droid},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			members := []string{`"nodeId":"n"`}
			if strings.HasSuffix(r.URL.Path, "/heartbeat") {
				members = []string{`"provisionTasks":[]`, `"commands":[]`}
			}
			if field != "" {
				members = append(members, field)
			}
			fmt.Fprintf(w, `{"success":true,"data":{%s}}`, strings.Join(members, ","))
		}))
		client := &farm.Client{BaseURL: server.URL, Token: "t", HTTP: server.Client()}
		registered, status, err := client.Register(context.Background(), "n", "h", farm.Report{})
		if status != farm.CallOK || !slices.Equal(registered.WorkspacePlatforms, want) {
			t.Errorf("registration, %s: %v (%v, %v), want %v", field, registered.WorkspacePlatforms, status, err, want)
		}
		beat, status, err := client.Heartbeat(context.Background(), "n", farm.Report{})
		if status != farm.CallOK || !slices.Equal(beat.WorkspacePlatforms, want) {
			t.Errorf("heartbeat, %s: %v (%v, %v), want %v", field, beat.WorkspacePlatforms, status, err, want)
		}
		server.Close()
	}
	if got := farm.WorkspacePlatforms(json.RawMessage(`[`)); got != nil {
		t.Errorf("broken JSON names nothing, got %v", got)
	}
}
