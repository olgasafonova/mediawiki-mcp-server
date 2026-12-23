package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/olgasafonova/mediawiki-mcp-server/tools"
	"github.com/olgasafonova/mediawiki-mcp-server/wiki"
)

func TestAnalyticsEnabled(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"off by default", nil, false},
		{"switch turns it on", map[string]string{"MEDIAWIKI_ANALYTICS": "1"}, true},
		{"true and spaces are accepted", map[string]string{"MEDIAWIKI_ANALYTICS": " True "}, true},
		{"switch set to 0", map[string]string{"MEDIAWIKI_ANALYTICS": "0"}, false},
		{"unclear value means off", map[string]string{"MEDIAWIKI_ANALYTICS": "no"}, false},
		{"own key alone does not turn it on", map[string]string{"POSTHOG_PROJECT_TOKEN": "phc_own"}, false},
		{"opt-out wins over the switch", map[string]string{"MEDIAWIKI_ANALYTICS": "1", "MEDIAWIKI_NO_ANALYTICS": "1"}, false},
		{"DO_NOT_TRACK wins over the switch", map[string]string{"MEDIAWIKI_ANALYTICS": "1", "DO_NOT_TRACK": "1"}, false},
		{"unclear opt-out still opts out", map[string]string{"MEDIAWIKI_ANALYTICS": "1", "DO_NOT_TRACK": "yes"}, false},
		{"opt-out set to 0 is no opt-out", map[string]string{"MEDIAWIKI_ANALYTICS": "1", "MEDIAWIKI_NO_ANALYTICS": "0", "DO_NOT_TRACK": "false"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := analyticsEnabled(func(k string) string { return tt.env[k] }); got != tt.want {
				t.Errorf("analyticsEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoadOrCreateInstallIDKeepsTheSameID(t *testing.T) {
	path := filepath.Join(t.TempDir(), ServerName, "install-id")
	first, err := loadOrCreateInstallID(path)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	if len(first) != 32 {
		t.Errorf("id %q: want 32 hex characters", first)
	}
	second, err := loadOrCreateInstallID(path)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if second != first {
		t.Errorf("second call gave %q, want the saved %q", second, first)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode %o, want 600", perm)
	}
}

func TestLoadOrCreateInstallIDReplacesAnEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "install-id")
	if err := os.WriteFile(path, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := loadOrCreateInstallID(path)
	if err != nil || id == "" {
		t.Fatalf("got %q, %v; want a new id", id, err)
	}
}

// A read-only container cannot save the ID; events still need a random one.
func TestInstallIDWithoutAWritableConfigFolder(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	setConfigHome(t, blocker)
	if id := installID(testLogger()); len(id) != 32 {
		t.Errorf("id %q: want 32 hex characters", id)
	}
}

func TestResultCount(t *testing.T) {
	tests := []struct {
		name   string
		tool   string
		result *mcp.CallToolResult
		want   int
		wantOK bool
	}{
		{"number", "mediawiki_search", &mcp.CallToolResult{StructuredContent: wiki.SearchResult{TotalHits: 3}}, 3, true},
		{"zero hits", "mediawiki_search", &mcp.CallToolResult{StructuredContent: wiki.SearchResult{}}, 0, true},
		{"list", "mediawiki_list_categories", &mcp.CallToolResult{StructuredContent: wiki.ListCategoriesResult{Categories: make([]wiki.CategoryInfo, 2)}}, 2, true},
		{"raw JSON", "mediawiki_search", &mcp.CallToolResult{StructuredContent: json.RawMessage(`{"total_hits":7}`)}, 7, true},
		{"tool without a count", "mediawiki_get_page", &mcp.CallToolResult{StructuredContent: wiki.PageContent{}}, 0, false},
		{"failed call", "mediawiki_search", &mcp.CallToolResult{IsError: true, StructuredContent: wiki.SearchResult{}}, 0, false},
		{"no structured content", "mediawiki_search", &mcp.CallToolResult{}, 0, false},
		{"structured content that is no object", "mediawiki_search", &mcp.CallToolResult{StructuredContent: []int{1}}, 0, false},
		{"structured content that is no JSON", "mediawiki_search", &mcp.CallToolResult{StructuredContent: func() {}}, 0, false},
		{"nil result", "mediawiki_search", nil, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := resultCount(tt.tool, tt.result)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("resultCount() = %d, %v; want %d, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// A renamed tool or result field would silently stop its count, so every entry
// in resultCountFields must match a registered tool and its output schema.
func TestResultCountFieldsMatchTheTools(t *testing.T) {
	server := newMCPServer(testLogger())
	tools.NewHandlerRegistry(nil, testLogger()).RegisterAll(server)
	session := connect(t, server)

	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	properties := map[string]map[string]any{}
	for _, tool := range listed.Tools {
		schema, _ := tool.OutputSchema.(map[string]any)
		properties[tool.Name], _ = schema["properties"].(map[string]any)
	}
	for tool, field := range resultCountFields {
		if _, ok := properties[tool][field]; !ok {
			t.Errorf("%s has no result field %q", tool, field)
		}
	}
}
