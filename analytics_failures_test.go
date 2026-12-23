package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	posthog "github.com/posthog/posthog-go/v2"
)

// newLog returns a logger and the text it has written.
func newLog() (*slog.Logger, *strings.Builder) {
	var text strings.Builder
	return slog.New(slog.NewTextHandler(&text, nil)), &text
}

// Someone who turned analytics on has to learn from the log why nothing
// arrives. The server itself works as if it were off.
func TestAnalyticsThatCannotStartSaysWhy(t *testing.T) {
	for _, tt := range []struct{ name, key, host, warning string }{
		{"build without a key", "", "", "this build has no PostHog key"},
		{"host that is no address", builtInKeyFixture, "://nowhere", "Usage analytics disabled"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
			posthogToken = tt.key // startAnalyticsRun puts the old key back
			t.Setenv("POSTHOG_HOST", tt.host)
			logger, text := newLog()
			server := newMCPServer(testLogger())
			setupAnalytics(server, logger)()

			if !strings.Contains(text.String(), tt.warning) {
				t.Errorf("log %q, want it to say %q", text, tt.warning)
			}
			if listsMissingCapabilityTool(t, connect(t, server)) {
				t.Errorf("%s is listed, but its reports go nowhere", missingCapabilityTool)
			}
			if sent := run.posthog.received(); len(sent) != 0 {
				t.Errorf("sent %v, want nothing", sent)
			}
		})
	}
}

// A network that swallows requests to PostHog must not keep the server from
// exiting.
func TestSilentPostHogDoesNotHoldUpTheExit(t *testing.T) {
	startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(func() { close(release); silent.Close() })
	t.Setenv("POSTHOG_HOST", silent.URL)

	logger, text := newLog()
	server := newMCPServer(testLogger())
	flush := setupAnalytics(server, logger)
	if _, err := connect(t, server).CallTool(t.Context(), &mcp.CallToolParams{Name: missingCapabilityTool, Arguments: map[string]any{"context": "x"}}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	flush()
	if took := time.Since(start); took > 3*analyticsShutdownTimeout {
		t.Errorf("exit took %s, want about %s", took, analyticsShutdownTimeout)
	}
	if !strings.Contains(text.String(), "PostHog flush failed") {
		t.Errorf("log %q, want it to say the flush failed", text)
	}
}

// Links to nowhere stand in for a config folder that cannot be written. Unlike
// a read-only folder they also stop root, which tests in a container run as.
func TestInstallIDThatCannotBeSaved(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Join(dir, "gone", "target"), link); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"folder cannot be made":  filepath.Join(link, "install-id"),
		"file cannot be written": link,
	} {
		t.Run(name, func(t *testing.T) {
			if id, err := loadOrCreateInstallID(path); err == nil || id != "" {
				t.Errorf("got %q, %v; want no ID and an error", id, err)
			}
		})
	}
}

// PostHog messages other than events, such as one that describes a person, have
// no list of allowed properties, so none may pass.
func TestOnlyEventsAreSent(t *testing.T) {
	message := posthog.Identify{DistinctId: canary, Properties: posthog.NewProperties().Set("name", canary)}
	if kept := keepAllowed(message); kept != nil {
		t.Errorf("%+v was kept", kept)
	}
}

func TestCallPropertiesWithoutACount(t *testing.T) {
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "mediawiki_get_page"}}
	properties, err := callProperties(t.Context(), req, &mcp.CallToolResult{}, nil)
	if err != nil || len(properties) != 0 {
		t.Errorf("got %v, %v; want nothing for a tool that counts nothing", properties, err)
	}
}

// A handler can fail without a result to read the error from.
func TestFailureWithoutAResult(t *testing.T) {
	if err := failure(nil, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want the handler's error", err)
	}
	if err := failure(nil, nil); err != nil {
		t.Errorf("got %v, want no error", err)
	}
}
