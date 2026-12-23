package wiki

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"
)

func TestCodeOf(t *testing.T) {
	post := func(cause error) error {
		return fmt.Errorf("request failed: %w", &url.Error{Op: "Post", URL: "https://wiki.example.com", Err: cause})
	}
	for _, tt := range []struct {
		name string
		err  error
		want ErrorCode
	}{
		{"given code, wrapped", fmt.Errorf("failed to get page: %w", coded(NotFoundCodePage, "page 'x' not found")), NotFoundCodePage},
		{"validation", &ValidationError{}, ValidationCodeInvalid},
		{"too large", &ContentTooLargeError{}, ValidationCodeTooLarge},
		{"dangerous", &DangerousContentError{}, ValidationCodeDangerous},
		{"SSRF guard inside a request error", post(&SSRFError{Code: SSRFCodePrivateIP}), SSRFCodePrivateIP},
		{"circuit open", &ErrCircuitOpen{}, APICodeCircuitOpen},
		{"HTTP 400", NewAPIError(400, nil), APICodeClientError},
		{"HTTP 401", NewAPIError(401, nil), AuthCodePermissionDenied},
		{"HTTP 403", NewAPIError(403, nil), AuthCodePermissionDenied},
		{"HTTP 429", NewAPIError(429, nil), RateLimitCodeExceeded},
		{"HTTP 502", NewAPIError(502, nil), APICodeServerError},
		{"canceled", post(context.Canceled), CodeCanceled},
		{"timeout", post(context.DeadlineExceeded), NetworkCodeTimeout},
		{"no network", post(&net.DNSError{Err: "no such host"}), NetworkCodeUnreachable},
		{"anything else", errors.New("odd"), CodeUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := CodeOf(tt.err); got != tt.want {
				t.Errorf("CodeOf(%v) = %s, want %s", tt.err, got, tt.want)
			}
		})
	}
}

// Extensions choose their own codes, which can name anything.
func TestAPIRefusalCodeNeverPassesOnTheWikisCode(t *testing.T) {
	for wikiCode, want := range map[string]ErrorCode{
		"missingtitle":                   NotFoundCodePage,
		"protectedpage":                  AuthCodePermissionDenied,
		"internal_api_error_DBException": APICodeServerError,
		"acme-secret-project-rule":       APICodeRefused,
		"":                               APICodeRefused,
	} {
		if got := apiRefusalCode(wikiCode); got != want {
			t.Errorf("apiRefusalCode(%q) = %s, want %s", wikiCode, got, want)
		}
	}
}

func TestDownloadCode(t *testing.T) {
	for status, want := range map[int]ErrorCode{404: NotFoundCodeFile, 403: AuthCodePermissionDenied, 500: APICodeServerError} {
		if got := downloadCode(status); got != want {
			t.Errorf("downloadCode(%d) = %s, want %s", status, got, want)
		}
	}
}

// Agents read the text, and the token retry looks for "badtoken" in it, so
// giving an error a code must not change it.
func TestWithCodeKeepsTheText(t *testing.T) {
	err := errors.New("title is required")
	if got := WithCode(ValidationCodeInvalid, err); got.Error() != err.Error() || !errors.Is(got, err) {
		t.Errorf("got %q, want %q", got, err)
	}
}
