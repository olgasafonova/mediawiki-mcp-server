package tools

import (
	"log/slog"
	"testing"

	"github.com/olgasafonova/mediawiki-mcp-server/wiki"
)

// A crash must be told apart from other failures in usage analytics.
func TestRecoveredPanicIsAnInternalError(t *testing.T) {
	registry := &HandlerRegistry{logger: slog.New(slog.DiscardHandler)}
	var err error
	func() {
		defer registry.recoverPanic("test_tool", &err)
		panic("boom")
	}()
	if got := wiki.CodeOf(err); got != wiki.CodeInternal {
		t.Errorf("code %s, want %s", got, wiki.CodeInternal)
	}
}
