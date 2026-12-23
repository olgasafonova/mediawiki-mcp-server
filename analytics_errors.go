package main

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/olgasafonova/mediawiki-mcp-server/wiki"
	posthog "github.com/posthog/posthog-go/v2"
	"github.com/posthog/posthog-go/v2/posthogmcp"
)

const (
	// errorCodeProperty holds the wiki.ErrorCode of a failed call.
	errorCodeProperty = "error_code"

	// errorTypeProperty is what PostHog groups failed calls by. The SDK fills
	// it with the Go type of the error, which says nothing here, and lets no
	// property resolver set it, so nameFailure does.
	errorTypeProperty = "$mcp_error_type"

	// refusedBySchema starts the error of go-sdk when the arguments do not
	// match a tool's input schema. No handler runs then, so the error has no
	// code of ours.
	refusedBySchema = `validating "arguments"`

	// errorTypeUnreachable is not one of PostHog's own names. None of those
	// fits a wiki that gave no answer at all.
	errorTypeUnreachable = "unreachable"
)

// errorTypes puts each code under one of the names PostHog groups failures by.
var errorTypes = map[wiki.ErrorCode]string{
	wiki.ValidationCodeInvalid:      posthogmcp.ErrorTypeValidation,
	wiki.ValidationCodeTooLarge:     posthogmcp.ErrorTypeValidation,
	wiki.ValidationCodeDangerous:    posthogmcp.ErrorTypeValidation,
	wiki.SSRFCodePrivateIP:          posthogmcp.ErrorTypePermission,
	wiki.SSRFCodeRedirect:           posthogmcp.ErrorTypePermission,
	wiki.SSRFCodeInvalidURL:         posthogmcp.ErrorTypeValidation,
	wiki.SSRFCodeDNSError:           errorTypeUnreachable,
	wiki.AuthCodeInvalidCredentials: posthogmcp.ErrorTypePermission,
	wiki.AuthCodeTokenExpired:       posthogmcp.ErrorTypePermission,
	wiki.AuthCodePermissionDenied:   posthogmcp.ErrorTypePermission,
	wiki.NotFoundCodePage:           posthogmcp.ErrorTypeNotFound,
	wiki.NotFoundCodeCategory:       posthogmcp.ErrorTypeNotFound,
	wiki.NotFoundCodeFile:           posthogmcp.ErrorTypeNotFound,
	wiki.RateLimitCodeExceeded:      posthogmcp.ErrorTypeRateLimited,
	wiki.RateLimitCodeBlocked:       posthogmcp.ErrorTypeRateLimited,
	wiki.APICodeClientError:         posthogmcp.ErrorTypeAPI4xx,
	wiki.APICodeRefused:             posthogmcp.ErrorTypeAPI4xx,
	wiki.APICodeEditConflict:        posthogmcp.ErrorTypeAPI4xx,
	wiki.APICodeServerError:         posthogmcp.ErrorTypeAPI5xx,
	wiki.APICodeReadOnly:            posthogmcp.ErrorTypeAPI5xx,
	wiki.APICodeCircuitOpen:         errorTypeUnreachable,
	wiki.NetworkCodeUnreachable:     errorTypeUnreachable,
	wiki.NetworkCodeTimeout:         posthogmcp.ErrorTypeTimeout,
	wiki.ConfigCodeMissing:          posthogmcp.ErrorTypeMissingContext,
	wiki.CodeCanceled:               posthogmcp.ErrorTypeCancelled,
	wiki.APICodeUnknown:             posthogmcp.ErrorTypeInternal,
	wiki.APICodeBadResponse:         posthogmcp.ErrorTypeInternal,
	wiki.CodeInternal:               posthogmcp.ErrorTypeInternal,
	wiki.CodeUnknown:                posthogmcp.ErrorTypeInternal,
}

// callProperties is what this server knows about a finished call and the SDK
// does not: the code of a failure, or how much a search or list tool found.
func callProperties(ctx context.Context, req *mcp.CallToolRequest, result *mcp.CallToolResult, handlerErr error) (posthog.Properties, error) {
	if err := failure(result, handlerErr); err != nil {
		return posthog.NewProperties().Set(errorCodeProperty, string(errorCode(err))), nil
	}
	return resultCountProperties(ctx, req, result, handlerErr)
}

// failure returns why a call failed, or nil when it did not.
func failure(result *mcp.CallToolResult, handlerErr error) error {
	if handlerErr != nil || result == nil {
		return handlerErr
	}
	return result.GetError()
}

func errorCode(err error) wiki.ErrorCode {
	if strings.HasPrefix(err.Error(), refusedBySchema) {
		return wiki.ValidationCodeInvalid
	}
	return wiki.CodeOf(err)
}

// nameFailure sets PostHog's error type from the code of a failed call.
func nameFailure(properties posthog.Properties) {
	if code, ok := properties[errorCodeProperty].(string); ok {
		if name, ok := errorTypes[wiki.ErrorCode(code)]; ok {
			properties.Set(errorTypeProperty, name)
		}
	}
}
