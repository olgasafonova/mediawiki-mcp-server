package wiki

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// Codes for failures that need no error type of their own. Like every
// ErrorCode they are fixed names: never text from the wiki or the caller.
const (
	// NotFoundCodeFile: the wiki has no such uploaded file.
	NotFoundCodeFile ErrorCode = "NOT_FOUND_FILE"

	// APICodeRefused: the wiki understood the request and said no, for a
	// reason without a code of its own, such as an abuse filter.
	APICodeRefused ErrorCode = "API_REFUSED"
	// APICodeReadOnly: the wiki is in read-only mode.
	APICodeReadOnly ErrorCode = "API_READ_ONLY"
	// APICodeEditConflict: someone else saved the page first.
	APICodeEditConflict ErrorCode = "API_EDIT_CONFLICT"
	// APICodeBadResponse: the answer lacks what the API promises, or is no JSON.
	APICodeBadResponse ErrorCode = "API_BAD_RESPONSE"
	// APICodeCircuitOpen: not sent, because recent calls to the wiki failed.
	APICodeCircuitOpen ErrorCode = "API_CIRCUIT_OPEN"

	// NetworkCodeTimeout: no answer in time.
	NetworkCodeTimeout ErrorCode = "NETWORK_TIMEOUT"
	// NetworkCodeUnreachable: no answer at all.
	NetworkCodeUnreachable ErrorCode = "NETWORK_UNREACHABLE"

	// ConfigCodeMissing: the server lacks a setting the call needs, such as
	// the wiki's address or a login.
	ConfigCodeMissing ErrorCode = "CONFIG_MISSING"
	// CodeCanceled: the client canceled the call.
	CodeCanceled ErrorCode = "CANCELED"
	// CodeInternal: a fault in this server.
	CodeInternal ErrorCode = "INTERNAL_ERROR"
	// CodeUnknown: none of the above. A failure that shows up here often
	// deserves a code of its own.
	CodeUnknown ErrorCode = "UNKNOWN_ERROR"
)

// coder is an error that knows its own code.
type coder interface {
	error
	ErrorCode() ErrorCode
}

// codedError gives a plain error a code.
type codedError struct {
	code ErrorCode
	err  error
}

func (e *codedError) Error() string        { return e.err.Error() }
func (e *codedError) Unwrap() error        { return e.err }
func (e *codedError) ErrorCode() ErrorCode { return e.code }

// WithCode gives err a code. Its text stays the same.
func WithCode(code ErrorCode, err error) error { return &codedError{code, err} }

// coded is fmt.Errorf for an error with a code.
func coded(code ErrorCode, format string, args ...any) error {
	return WithCode(code, fmt.Errorf(format, args...))
}

// ErrorCode returns the structured error code for programmatic handling
func (e *ValidationError) ErrorCode() ErrorCode { return ValidationCodeInvalid }

// ErrorCode returns the structured error code for programmatic handling
func (e *ContentTooLargeError) ErrorCode() ErrorCode { return ValidationCodeTooLarge }

// ErrorCode returns the structured error code for programmatic handling
func (e *DangerousContentError) ErrorCode() ErrorCode { return ValidationCodeDangerous }

// ErrorCode returns the structured error code for programmatic handling
func (e ErrCircuitOpen) ErrorCode() ErrorCode { return APICodeCircuitOpen }

// CodeOf returns the code of err: its own, or the one its cause implies.
func CodeOf(err error) ErrorCode {
	if api, ok := errors.AsType[*APIError](err); ok {
		return httpStatusCode(api.StatusCode)
	}
	if known, ok := errors.AsType[coder](err); ok {
		return known.ErrorCode()
	}
	if errors.Is(err, context.Canceled) {
		return CodeCanceled
	}
	return networkCode(err)
}

// networkCode is the code of an error that came from the network, if it did.
func networkCode(err error) ErrorCode {
	network, ok := errors.AsType[net.Error](err)
	switch {
	case !ok:
		return CodeUnknown
	case network.Timeout():
		return NetworkCodeTimeout
	default:
		return NetworkCodeUnreachable
	}
}

// httpStatusCode is classifyHTTPStatus with the statuses that say more than
// "4xx" told apart, as the CLI's exit codes do.
func httpStatusCode(status int) ErrorCode {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return AuthCodePermissionDenied
	case http.StatusTooManyRequests:
		return RateLimitCodeExceeded
	default:
		return classifyHTTPStatus(status)
	}
}

// downloadCode is httpStatusCode for a file download, where 404 means the file.
func downloadCode(status int) ErrorCode {
	if status == http.StatusNotFound {
		return NotFoundCodeFile
	}
	return httpStatusCode(status)
}

// apiRefusalCodes sorts the error codes MediaWiki itself answers with.
var apiRefusalCodes = map[string]ErrorCode{
	"missingtitle":     NotFoundCodePage,
	"nosuchpageid":     NotFoundCodePage,
	"nosuchrevid":      NotFoundCodePage,
	"nosuchsection":    NotFoundCodePage,
	"invalidtitle":     ValidationCodeInvalid,
	"badvalue":         ValidationCodeInvalid,
	"missingparam":     ValidationCodeInvalid,
	"contenttoobig":    ValidationCodeTooLarge,
	"permissiondenied": AuthCodePermissionDenied,
	"readapidenied":    AuthCodePermissionDenied,
	"writeapidenied":   AuthCodePermissionDenied,
	"protectedpage":    AuthCodePermissionDenied,
	"protectedtitle":   AuthCodePermissionDenied,
	"blocked":          AuthCodePermissionDenied,
	"badtoken":         AuthCodeTokenExpired,
	"assertuserfailed": AuthCodeTokenExpired,
	"assertbotfailed":  AuthCodeTokenExpired,
	"ratelimited":      RateLimitCodeExceeded,
	"readonly":         APICodeReadOnly,
	"editconflict":     APICodeEditConflict,
}

// apiRefusalCode returns the code for an error the wiki's API answered with.
// Extensions add codes of their own, so the wiki's code is never passed on.
func apiRefusalCode(wikiCode string) ErrorCode {
	if code, ok := apiRefusalCodes[wikiCode]; ok {
		return code
	}
	if strings.HasPrefix(wikiCode, "internal_api_error") {
		return APICodeServerError
	}
	return APICodeRefused
}
