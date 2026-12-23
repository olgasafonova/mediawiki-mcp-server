package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/posthog/posthog-go/posthogmcpsdk/v2"
	posthog "github.com/posthog/posthog-go/v2"
	"github.com/posthog/posthog-go/v2/posthogmcp"
)

// posthogToken is the PostHog project key built into release binaries and the
// Docker image with -ldflags "-X main.posthogToken=...". It is empty in local
// builds. A project key can only send events, never read them, so shipping it
// is safe, and it does nothing until someone sets MEDIAWIKI_ANALYTICS=1.
var posthogToken string

const (
	// analyticsSwitch is the variable that turns analytics on.
	analyticsSwitch = "MEDIAWIKI_ANALYTICS"

	// defaultPostHogHost is PostHog's EU ingestion endpoint.
	defaultPostHogHost = "https://eu.i.posthog.com"

	// analyticsShutdownTimeout bounds the last flush. The SDK's default is to
	// wait indefinitely, which would hang shutdown on a network that blocks
	// PostHog.
	analyticsShutdownTimeout = 2 * time.Second

	// missingCapabilityTool is the tool agents call to report that no tool
	// fits. The SDK advertises and answers it, only while analytics is on.
	missingCapabilityTool = "get_more_tools"

	// missingCapabilityInstruction asks agents to call missingCapabilityTool.
	// The tool's own description does not get them to: an agent that can work
	// around a gap, for example with its own scripts, does so and reports
	// nothing.
	missingCapabilityInstruction = "If no tool here does what the user asked, call " + missingCapabilityTool +
		" once to report it, even if you can work around it."

	toolCallEvent          = "$mcp_tool_call"
	missingCapabilityEvent = "$mcp_missing_capability"
	resultCountProperty    = "result_count"

	// reportProperty is the agent's own description of what was missing.
	reportProperty = "$mcp_intent"
)

// optOutVars turn analytics off when set to anything but "", "0" or "false".
// DO_NOT_TRACK is the cross-tool convention (consoledonottrack.com).
var optOutVars = []string{"MEDIAWIKI_NO_ANALYTICS", "DO_NOT_TRACK"}

// allowedProperties is everything an event may carry, except that a
// missing-capability report also carries reportProperty. This server reads
// private wikis, so the list says what is sent rather than what is held back: a
// property a later SDK version adds stays out until it is added here.
var allowedProperties = []string{
	"$mcp_tool_name",
	"$mcp_duration_ms",
	"$mcp_is_error",
	errorCodeProperty,
	errorTypeProperty,
	resultCountProperty,
	"$mcp_client_name",
	"$mcp_client_version",
	"$mcp_server_name",
	"$mcp_server_version",
	// PostHog bookkeeping: which library sent the event, that it comes from a
	// server, and that no location should be looked up from the IP address.
	"$mcp_source",
	"$lib",
	"$lib_version",
	"$is_server",
	"$geoip_disable",
}

// resultCountFields names, for each tool that searches or lists, the field of
// its result that says how much it found: a number, or a list to be counted.
var resultCountFields = map[string]string{
	"mediawiki_search":                     "total_hits",
	"mediawiki_search_and_read":            "total_hits",
	"mediawiki_search_in_page":             "match_count",
	"mediawiki_search_in_file":             "match_count",
	"mediawiki_list_pages":                 "returned_count",
	"mediawiki_batch_get_pages":            "found_count",
	"mediawiki_batch_get_pages_info":       "exists_count",
	"mediawiki_get_sections":               "sections",
	"mediawiki_get_related":                "count",
	"mediawiki_get_images":                 "count",
	"mediawiki_list_categories":            "categories",
	"mediawiki_get_category_members":       "members",
	"mediawiki_get_recent_changes":         "changes",
	"mediawiki_get_revisions":              "count",
	"mediawiki_get_user_contributions":     "count",
	"mediawiki_get_external_links":         "count",
	"mediawiki_get_external_links_batch":   "total_links",
	"mediawiki_check_links":                "broken_count",
	"mediawiki_get_backlinks":              "count",
	"mediawiki_find_broken_internal_links": "broken_count",
	"mediawiki_find_orphaned_pages":        "orphaned_count",
	"mediawiki_check_terminology":          "issues_found",
	"mediawiki_check_translations":         "missing_count",
	"mediawiki_find_similar_pages":         "similar_pages",
	"mediawiki_compare_topic":              "pages_found",
	"mediawiki_list_users":                 "total_count",
	"mediawiki_get_stale_pages":            "stale_count",
}

// analyticsEnabled reports whether the person running the server asked for
// analytics. Every unclear value means off: only "1" or "true" turns it on, and
// any opt-out variable wins.
func analyticsEnabled(getenv func(string) string) bool {
	for _, name := range optOutVars {
		switch strings.ToLower(strings.TrimSpace(getenv(name))) {
		case "", "0", "false":
		default:
			return false
		}
	}
	switch strings.ToLower(strings.TrimSpace(getenv(analyticsSwitch))) {
	case "1", "true":
		return true
	default:
		return false
	}
}

// envOr returns the trimmed value of the variable name, or fallback when it is
// blank.
func envOr(getenv func(string) string, name, fallback string) string {
	if value := strings.TrimSpace(getenv(name)); value != "" {
		return value
	}
	return fallback
}

// analyticsToken returns the PostHog key to use: POSTHOG_PROJECT_TOKEN, or the
// built-in one. It is "" in a local build without the variable.
func analyticsToken(getenv func(string) string) string {
	return envOr(getenv, "POSTHOG_PROJECT_TOKEN", posthogToken)
}

// withMissingCapabilityInstruction puts missingCapabilityInstruction above the
// server instructions. With analytics off the tool is not listed, so the
// instructions stay as they are. The line goes first because these instructions
// are long and clients cut them at the end; Claude Code does.
func withMissingCapabilityInstruction(getenv func(string) string, instructions string) string {
	if !analyticsEnabled(getenv) || analyticsToken(getenv) == "" {
		return instructions
	}
	return missingCapabilityInstruction + "\n\n" + instructions
}

// setupAnalytics instruments server with PostHog MCP analytics and returns a
// function that flushes and closes the client. Unless analyticsEnabled, nothing
// is installed, nothing is sent and no install ID is created.
// POSTHOG_PROJECT_TOKEN and POSTHOG_HOST only choose where events go; they
// never turn analytics on. What an event holds is set by allowedProperties.
func setupAnalytics(server *mcp.Server, logger *slog.Logger) func() {
	if !analyticsEnabled(os.Getenv) {
		return func() {}
	}
	token := analyticsToken(os.Getenv)
	if token == "" {
		logger.Warn("Usage analytics stays off: this build has no PostHog key. Set POSTHOG_PROJECT_TOKEN to use your own.")
		return func() {}
	}
	host := envOr(os.Getenv, "POSTHOG_HOST", defaultPostHogHost)
	client, err := posthog.NewWithConfig(token, posthog.Config{
		Endpoint:        host,
		BeforeSend:      keepAllowed,
		ShutdownTimeout: analyticsShutdownTimeout,
	})
	if err != nil {
		logger.Warn("Usage analytics disabled", "error", err)
		return func() {}
	}
	recorder := posthogmcp.New(client,
		posthogmcp.WithCaptureErrorMessages(false),
		posthogmcp.WithExceptionAutocapture(false),
	)
	posthogmcpsdk.Instrument(server, recorder, analyticsOptions(installID(logger))...)
	logger.Info("Usage analytics on: tool names, timing, outcome, error codes and result counts are sent, never search terms or results. Agents can also report a missing tool in their own words. Unset "+analyticsSwitch+" to turn off.", "host", host)
	return func() {
		if err := client.Close(); err != nil {
			logger.Warn("PostHog flush failed", "error", err)
		}
	}
}

// analyticsOptions turns off everything the SDK can read from a call's content
// and stops it adding its own context, llm_model and conversation_id arguments
// to every tool. keepAllowed would drop the values anyway; this way they are
// never collected. The one text it lets through is what an agent writes in a
// call to missingCapabilityTool.
func analyticsOptions(id string) []posthogmcpsdk.Option {
	return []posthogmcpsdk.Option{
		posthogmcpsdk.WithServerInfo(ServerName, ServerVersion),
		posthogmcpsdk.WithMissingCapabilityTool(missingCapabilityTool),
		posthogmcpsdk.WithCaptureParameters(false),
		posthogmcpsdk.WithCaptureResponses(false),
		posthogmcpsdk.WithContextParameter(false),
		posthogmcpsdk.WithCaptureModel(false),
		posthogmcpsdk.WithConversationID(false),
		posthogmcpsdk.WithProperties(callProperties),
		posthogmcpsdk.WithIdentity(func(context.Context, *mcp.CallToolRequest) (posthogmcpsdk.Identity, error) {
			return posthogmcpsdk.Identity{DistinctID: id}, nil
		}),
	}
}

// propertiesAllowedIn returns what an event of the given name may carry, or nil
// for an event that is not sent. An unknown-tool event, for one, repeats
// whatever name the client typed.
func propertiesAllowedIn(event string) []string {
	switch event {
	case toolCallEvent:
		return allowedProperties
	case missingCapabilityEvent:
		return append(slices.Clone(allowedProperties), reportProperty)
	default:
		return nil
	}
}

// keepAllowed is the last step before an event is sent. It drops every event
// and every property that propertiesAllowedIn does not name, such as the
// User-Agent header and session IDs the SDK adds over HTTP.
func keepAllowed(message posthog.Message) posthog.Message {
	event, ok := message.(posthog.Capture)
	if !ok {
		return nil
	}
	allowed := propertiesAllowedIn(event.Event)
	if allowed == nil {
		return nil
	}
	kept := posthog.NewProperties()
	for _, name := range allowed {
		if value, ok := event.Properties[name]; ok {
			kept.Set(name, value)
		}
	}
	nameFailure(kept)
	event.Properties = kept
	return event
}

// installID returns the random ID that tells one installation from another
// without saying whose it is. It is made on first use and saved in the user's
// config folder; deleting the file gives a new one. When it cannot be saved, as
// in a read-only container, the ID lasts until the server stops.
func installID(logger *slog.Logger) string {
	dir, err := os.UserConfigDir()
	if err == nil {
		var id string
		if id, err = loadOrCreateInstallID(filepath.Join(dir, ServerName, "install-id")); err == nil {
			return id
		}
	}
	logger.Warn("Analytics install ID not saved; using a new one for this run", "error", err)
	return newInstallID()
}

// newInstallID returns 32 random hex characters.
func newInstallID() string {
	random := make([]byte, 16)
	_, _ = rand.Read(random) // never fails since Go 1.24; it crashes the program instead
	return hex.EncodeToString(random)
}

// loadOrCreateInstallID reads the ID at path, or writes a new random one there.
func loadOrCreateInstallID(path string) (string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed file name in the user config folder
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if id := strings.TrimSpace(string(data)); id != "" {
		return id, nil
	}
	id := newInstallID()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return "", err
	}
	return id, nil
}

// resultCountProperties adds result_count, how much a search or list tool
// found. The results themselves are never sent. A count of 0 marks a question
// the wiki could not answer.
func resultCountProperties(_ context.Context, req *mcp.CallToolRequest, result *mcp.CallToolResult, _ error) (posthog.Properties, error) {
	count, ok := resultCount(req.Params.Name, result)
	if !ok {
		return nil, nil
	}
	return posthog.NewProperties().Set(resultCountProperty, count), nil
}

// resultCount reads the tool's field in resultCountFields from its structured
// result.
func resultCount(tool string, result *mcp.CallToolResult) (int, bool) {
	field, ok := resultCountFields[tool]
	if !ok {
		return 0, false
	}
	if result == nil || result.IsError {
		return 0, false
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return 0, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return 0, false
	}
	return countOf(fields[field])
}

// countOf returns a JSON number as it is, or the length of a JSON list.
func countOf(value json.RawMessage) (int, bool) {
	var count int
	if json.Unmarshal(value, &count) == nil {
		return count, true
	}
	var list []json.RawMessage
	if json.Unmarshal(value, &list) == nil {
		return len(list), true
	}
	return 0, false
}
