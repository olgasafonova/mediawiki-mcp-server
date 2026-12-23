package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/olgasafonova/mediawiki-mcp-server/tools"
	"github.com/olgasafonova/mediawiki-mcp-server/wiki"
)

// canary marks every string that must never leave the machine: the tests put it
// in search terms, page titles, page text, error text, tool names and headers.
const canary = "zzcanary"

// builtInKeyFixture stands in for the key a release build carries. It is made
// up; a named constant keeps the plugin scanner from reading it as a secret.
const builtInKeyFixture = "phc_builtin"

// fakePostHog records the raw body of every request it gets.
type fakePostHog struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
}

func newFakePostHog(t *testing.T) *fakePostHog {
	t.Helper()
	fake := &fakePostHog{}
	fake.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fake.mu.Lock()
		fake.bodies = append(fake.bodies, string(body))
		fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(fake.Close)
	return fake
}

func (f *fakePostHog) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.bodies)
}

// sentEvent is one event as PostHog receives it.
type sentEvent struct {
	Event      string         `json:"event"`
	DistinctID string         `json:"distinct_id"`
	Properties map[string]any `json:"properties"`
}

func (f *fakePostHog) events(t *testing.T) []sentEvent {
	t.Helper()
	var all []sentEvent
	for _, body := range f.received() {
		var request struct {
			Batch []sentEvent `json:"batch"`
		}
		if err := json.Unmarshal([]byte(body), &request); err != nil {
			t.Fatalf("PostHog request is not JSON: %v\n%s", err, body)
		}
		all = append(all, request.Batch...)
	}
	return all
}

// newFakeWiki answers searches with one hit and everything else with an error,
// both full of canaries.
func newFakeWiki(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.FormValue("list") == "search" {
			_, _ = io.WriteString(w, `{"query":{"searchinfo":{"totalhits":1},"search":[{"pageid":1,"title":"`+canary+` title","snippet":"`+canary+` text","size":1}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"error":{"code":"internal","info":"`+canary+` error"}}`)
	}))
	t.Cleanup(server.Close)
	return server
}

// setConfigHome points os.UserConfigDir into dir on macOS and Linux.
func setConfigHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
}

// analyticsRun is the real server, set up as main does it, with PostHog and the
// wiki replaced by local servers.
type analyticsRun struct {
	server  *mcp.Server
	posthog *fakePostHog
	wikiURL string
	home    string
	flush   func()
}

// startAnalyticsRun builds a release-like server, with a built-in key, under
// env. Everything the fake PostHog gets would have gone to PostHog.
func startAnalyticsRun(t *testing.T, env map[string]string) *analyticsRun {
	t.Helper()
	return startAnalyticsRunOn(t, newFakeWiki(t).URL, env)
}

// startAnalyticsRunOn is startAnalyticsRun with a given wiki.
func startAnalyticsRunOn(t *testing.T, wikiURL string, env map[string]string) *analyticsRun {
	t.Helper()
	builtIn := posthogToken
	t.Cleanup(func() { posthogToken = builtIn })
	posthogToken = builtInKeyFixture

	run := &analyticsRun{posthog: newFakePostHog(t), wikiURL: wikiURL, home: t.TempDir()}
	setConfigHome(t, run.home)
	for _, name := range []string{"MEDIAWIKI_ANALYTICS", "MEDIAWIKI_NO_ANALYTICS", "DO_NOT_TRACK", "POSTHOG_PROJECT_TOKEN"} {
		t.Setenv(name, env[name])
	}
	t.Setenv("POSTHOG_HOST", run.posthog.URL)

	logger := testLogger()
	client := wiki.NewClient(&wiki.Config{BaseURL: run.wikiURL, Timeout: 5 * time.Second, MaxRetries: 1, UserAgent: "test"}, logger)
	t.Cleanup(client.Close)
	run.server = newMCPServer(logger)
	run.flush = setupAnalytics(run.server, logger)
	tools.NewHandlerRegistry(client, logger).RegisterAll(run.server)
	return run
}

// connect returns a client session on server over an in-memory transport.
func connect(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "9"}, nil).Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// callTools makes a successful call, a failing call and a call to a tool that
// does not exist, then flushes.
func (run *analyticsRun) callTools(t *testing.T) {
	t.Helper()
	session := connect(t, run.server)

	found, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "mediawiki_search", Arguments: map[string]any{"query": canary}})
	if err != nil || found.IsError {
		t.Fatalf("search should succeed: %v, %+v", err, found)
	}
	failed, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "mediawiki_get_page", Arguments: map[string]any{"title": canary}})
	if err != nil || !failed.IsError {
		t.Fatalf("get_page should fail as a tool error: %v, %+v", err, failed)
	}
	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: canary}); err == nil {
		t.Fatal("an unknown tool should fail")
	}
	run.flush()
}

// installIDFiles lists the install-id files under the run's home folder.
func (run *analyticsRun) installIDFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(run.home, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Name() == "install-id" {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// The promise in the README: nothing is sent, and no install ID is created,
// unless MEDIAWIKI_ANALYTICS=1 is set, even in a build with a key, and an
// opt-out always wins. TestAnalyticsEvents makes the same calls with analytics
// on and does see events, so an empty result here is not a broken test.
func TestNothingIsSentWithoutOptIn(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"default", nil},
		{"own key without the switch", map[string]string{"POSTHOG_PROJECT_TOKEN": "phc_own"}},
		{"switch and MEDIAWIKI_NO_ANALYTICS", map[string]string{"MEDIAWIKI_ANALYTICS": "1", "MEDIAWIKI_NO_ANALYTICS": "1"}},
		{"switch and DO_NOT_TRACK", map[string]string{"MEDIAWIKI_ANALYTICS": "1", "DO_NOT_TRACK": "1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := startAnalyticsRun(t, tt.env)
			run.callTools(t)
			if bodies := run.posthog.received(); len(bodies) != 0 {
				t.Errorf("sent %d requests, want none:\n%s", len(bodies), strings.Join(bodies, "\n"))
			}
			if files := run.installIDFiles(t); len(files) != 0 {
				t.Errorf("install ID created: %v", files)
			}
		})
	}
}

func TestAnalyticsEvents(t *testing.T) {
	run := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	run.callTools(t)

	events := run.posthog.events(t)
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2 (search, get_page): %+v", len(events), events)
	}
	assertNothingPrivate(t, run)

	files := run.installIDFiles(t)
	if len(files) != 1 {
		t.Fatalf("install ID files %v, want one", files)
	}
	id, err := loadOrCreateInstallID(files[0])
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(events, func(a, b sentEvent) int {
		return strings.Compare(b.Properties["$mcp_tool_name"].(string), a.Properties["$mcp_tool_name"].(string))
	})
	search, page := events[0], events[1]
	for _, event := range events {
		if event.DistinctID != id {
			t.Errorf("distinct ID %q, want the install ID %q", event.DistinctID, id)
		}
		assertProperty(t, event, "$mcp_client_name", "test-client")
		assertProperty(t, event, "$mcp_client_version", "9")
		assertProperty(t, event, "$mcp_server_version", ServerVersion)
		if _, ok := event.Properties["$mcp_duration_ms"].(float64); !ok {
			t.Errorf("no duration in %v", event.Properties)
		}
	}
	assertProperty(t, search, "$mcp_tool_name", "mediawiki_search")
	assertProperty(t, search, "$mcp_is_error", false)
	assertProperty(t, search, "result_count", 1.0)
	assertProperty(t, page, "$mcp_tool_name", "mediawiki_get_page")
	assertProperty(t, page, "$mcp_is_error", true)
}

// listsMissingCapabilityTool reports whether agents are shown get_more_tools.
func listsMissingCapabilityTool(t *testing.T, session *mcp.ClientSession) bool {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(listed.Tools, func(tool *mcp.Tool) bool { return tool.Name == missingCapabilityTool })
}

// A report is the one event that carries text an agent wrote. It holds the
// description without email addresses and phone numbers, and nothing else the
// call was given.
func TestMissingCapabilityReport(t *testing.T) {
	run := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	session := connect(t, run.server)

	const report = "Export a category as PDF"
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: missingCapabilityTool, Arguments: map[string]any{
		"context": report + " for " + canary + "@example.com, +1 415-555-0142",
		"title":   canary,
	}})
	if err != nil || result.IsError {
		t.Fatalf("the report should succeed: %v, %+v", err, result)
	}
	run.flush()

	events := run.posthog.events(t)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1: %+v", len(events), events)
	}
	if events[0].Event != missingCapabilityEvent {
		t.Errorf("event %q, want %q", events[0].Event, missingCapabilityEvent)
	}
	assertOnlyAllowedProperties(t, events[0])
	assertProperty(t, events[0], "$mcp_client_name", "test-client")
	if got, _ := events[0].Properties[reportProperty].(string); !strings.HasPrefix(got, report) {
		t.Errorf("%s = %q, want the agent's description", reportProperty, got)
	}
	assertNotSent(t, run, canary, "415-555-0142")
}

func TestMissingCapabilityToolIsListedOnlyWithOptIn(t *testing.T) {
	off := startAnalyticsRun(t, nil)
	if listsMissingCapabilityTool(t, connect(t, off.server)) {
		t.Errorf("%s is listed with analytics off", missingCapabilityTool)
	}
	on := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	if !listsMissingCapabilityTool(t, connect(t, on.server)) {
		t.Errorf("%s is not listed with analytics on", missingCapabilityTool)
	}
}

// The instructions ask for a report only when the tool that takes it is
// listed: with analytics off they are the tool guide alone.
func TestInstructionsAskForReportOnlyWithOptIn(t *testing.T) {
	on := map[string]string{"MEDIAWIKI_ANALYTICS": "1"}
	asking := missingCapabilityInstruction + "\n\n" + serverInstructions
	for _, tt := range []struct {
		name, builtInKey string
		env              map[string]string
		want             string
	}{
		{"on", builtInKeyFixture, on, asking},
		{"default", builtInKeyFixture, nil, serverInstructions},
		{"opted out", builtInKeyFixture, map[string]string{"MEDIAWIKI_ANALYTICS": "1", "DO_NOT_TRACK": "1"}, serverInstructions},
		{"on in a build without a key", "", on, serverInstructions},
	} {
		t.Run(tt.name, func(t *testing.T) {
			startAnalyticsRun(t, tt.env)
			posthogToken = tt.builtInKey // startAnalyticsRun puts the old key back
			got := connect(t, newMCPServer(testLogger())).InitializeResult().Instructions
			if got != tt.want {
				t.Errorf("instructions start %.120q, want %.120q", got, tt.want)
			}
		})
	}
}

// Over HTTP the SDK also reads request headers and client metadata, which can
// identify a user of a shared server.
func TestAnalyticsOverHTTPSendsNoHeadersOrSessions(t *testing.T) {
	run := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	secured := newSecuredHandler(httpServerConfig{Server: run.server, Logger: testLogger()}, nil)

	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mediawiki_search","arguments":{"query":"` + canary + `"},"_meta":{` +
		`"openai/session":"` + canary + `-session","openai/subject":"` + canary + `-user",` +
		`"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test-client","version":"9"},` +
		`"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.RemoteAddr = "192.168.1.1:12345"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", "mediawiki_search")
	req.Header.Set("User-Agent", canary+"-agent")
	req.Header.Set("X-Anthropic-Client", canary+"-vendor")
	w := httptest.NewRecorder()
	secured.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), canary+" title") {
		t.Fatalf("search over HTTP failed: %d %s", w.Code, w.Body.String())
	}
	run.flush()

	if events := run.posthog.events(t); len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	assertNothingPrivate(t, run)
	if sent := strings.Join(run.posthog.received(), "\n"); strings.Contains(sent, "192.168.1.1") {
		t.Errorf("the client's address was sent:\n%s", sent)
	}
}

// assertNothingPrivate checks the raw requests for canaries and the wiki
// address, and every event for properties outside allowedProperties.
func assertNothingPrivate(t *testing.T, run *analyticsRun) {
	t.Helper()
	assertNotSent(t, run, canary, strings.TrimPrefix(run.wikiURL, "http://"))
	for _, event := range run.posthog.events(t) {
		if event.Event != toolCallEvent {
			t.Errorf("event %q was sent", event.Event)
		}
		assertOnlyAllowedProperties(t, event)
	}
}

// assertNotSent checks the raw requests PostHog got for each of the strings.
func assertNotSent(t *testing.T, run *analyticsRun, private ...string) {
	t.Helper()
	sent := strings.Join(run.posthog.received(), "\n")
	for _, text := range private {
		if strings.Contains(sent, text) {
			t.Errorf("%q was sent:\n%s", text, sent)
		}
	}
}

func assertOnlyAllowedProperties(t *testing.T, event sentEvent) {
	t.Helper()
	for name := range event.Properties {
		if !slices.Contains(propertiesAllowedIn(event.Event), name) {
			t.Errorf("property %q was sent", name)
		}
	}
}

func assertProperty(t *testing.T, event sentEvent, name string, want any) {
	t.Helper()
	if got := event.Properties[name]; got != want {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}
