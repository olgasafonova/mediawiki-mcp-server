package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/olgasafonova/mediawiki-mcp-server/wiki"
)

// wikiAnswering returns the address of a wiki that gives every request the same
// answer, or of one that does not answer when status is 0.
func wikiAnswering(t *testing.T, status int, body string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	if status == 0 {
		server.Close()
	} else {
		t.Cleanup(server.Close)
	}
	return server.URL
}

// Every failure reaches PostHog with its code and with PostHog's own name for
// that kind of failure, and with nothing the wiki or the caller wrote.
func TestFailedCallsSayWhatFailed(t *testing.T) {
	refusedWith := func(code string) string {
		return `{"error":{"code":"` + code + `","info":"` + canary + `"}}`
	}
	page := map[string]any{"title": canary}
	for _, tt := range []struct {
		name      string
		status    int
		body      string
		arguments map[string]any
		code      wiki.ErrorCode
		errorType string
	}{
		{"no such page", 200, `{"query":{"pages":{"-1":{"title":"` + canary + `","missing":""}}}}`, page, wiki.NotFoundCodePage, "not_found"},
		{"wiki refuses with a known code", 200, refusedWith("readapidenied"), page, wiki.AuthCodePermissionDenied, "permission"},
		{"wiki refuses with a code of its own", 200, refusedWith(canary), page, wiki.APICodeRefused, "api_4xx"},
		{"answer is not JSON", 200, "<html>" + canary, page, wiki.APICodeBadResponse, "internal"},
		{"forbidden", 403, canary, page, wiki.AuthCodePermissionDenied, "permission"},
		{"wiki is down", 503, canary, page, wiki.APICodeServerError, "api_5xx"},
		{"nobody answers", 0, "", page, wiki.NetworkCodeUnreachable, "unreachable"},
		{"argument missing", 200, "{}", map[string]any{}, wiki.ValidationCodeInvalid, "validation"},
		{"argument empty", 200, "{}", map[string]any{"title": ""}, wiki.ValidationCodeInvalid, "validation"},
		{"argument unknown", 200, "{}", map[string]any{"title": "x", canary: 1}, wiki.ValidationCodeInvalid, "validation"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := startAnalyticsRunOn(t, wikiAnswering(t, tt.status, tt.body), map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
			result, err := connect(t, run.server).CallTool(t.Context(), &mcp.CallToolParams{Name: "mediawiki_get_page", Arguments: tt.arguments})
			if err != nil || !result.IsError {
				t.Fatalf("the call should fail as a tool error: %v, %+v", err, result)
			}
			run.flush()

			events := run.posthog.events(t)
			if len(events) != 1 {
				t.Fatalf("got %d events, want 1: %+v", len(events), events)
			}
			assertNothingPrivate(t, run)
			assertProperty(t, events[0], "$mcp_is_error", true)
			assertProperty(t, events[0], errorCodeProperty, string(tt.code))
			assertProperty(t, events[0], errorTypeProperty, tt.errorType)
		})
	}
}

func TestSuccessfulCallSendsNoErrorCode(t *testing.T) {
	run := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	if _, err := connect(t, run.server).CallTool(t.Context(), &mcp.CallToolParams{Name: "mediawiki_search", Arguments: map[string]any{"query": canary}}); err != nil {
		t.Fatal(err)
	}
	run.flush()

	events := run.posthog.events(t)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1: %+v", len(events), events)
	}
	assertProperty(t, events[0], "$mcp_is_error", false)
	for _, name := range []string{errorCodeProperty, errorTypeProperty} {
		if value, ok := events[0].Properties[name]; ok {
			t.Errorf("%s = %v was sent for a call that did not fail", name, value)
		}
	}
}
