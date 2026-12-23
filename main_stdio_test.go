package main

import (
	"flag"
	"os"
	"os/signal"
	"syscall"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/olgasafonova/mediawiki-mcp-server/wiki"
)

func newPipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = r.Close(), w.Close() })
	return r, w
}

// startMain runs main over stdio, the way an MCP client starts the server. It
// returns the client's session; main has returned once exited is closed.
func startMain(t *testing.T) (session *mcp.ClientSession, exited <-chan struct{}) {
	t.Helper()
	for _, name := range []string{"MEDIAWIKI_URL", "MEDIAWIKI_AUDIT_LOG", "OTEL_ENABLED", "OTEL_EXPORTER_OTLP_ENDPOINT"} {
		t.Setenv(name, "")
	}
	args, flags, stdin, stdout := os.Args, flag.CommandLine, os.Stdin, os.Stdout
	t.Cleanup(func() {
		os.Args, flag.CommandLine, os.Stdin, os.Stdout = args, flags, stdin, stdout
		signal.Reset(syscall.SIGINT, syscall.SIGTERM)
	})
	serverIn, clientOut := newPipe(t)
	clientIn, serverOut := newPipe(t)
	os.Args, flag.CommandLine = []string{ServerName}, flag.NewFlagSet(ServerName, flag.ContinueOnError)
	os.Stdin, os.Stdout = serverIn, serverOut

	done := make(chan struct{})
	go func() {
		defer close(done)
		main()
	}()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "9"}, nil).
		Connect(t.Context(), &mcp.IOTransport{Reader: clientIn, Writer: clientOut}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	return session, done
}

// Events wait in a queue, and most sessions end before it is full, so main has
// to send what is left when the client goes away.
func TestMainSendsItsEventsBeforeItExits(t *testing.T) {
	run := startAnalyticsRun(t, map[string]string{"MEDIAWIKI_ANALYTICS": "1"})
	session, exited := startMain(t)

	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "mediawiki_search", Arguments: map[string]any{"query": canary}})
	if err != nil || !result.IsError {
		t.Fatalf("a search without a wiki address should fail as a tool error: %v, %+v", err, result)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	<-exited

	events := run.posthog.events(t)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1: %+v", len(events), events)
	}
	assertNothingPrivate(t, run)
	assertProperty(t, events[0], "$mcp_tool_name", "mediawiki_search")
	assertProperty(t, events[0], errorCodeProperty, string(wiki.ConfigCodeMissing))
}
