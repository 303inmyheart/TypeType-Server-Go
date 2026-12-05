package plugins

import (
	"errors"
	"fmt"
	"net/http"
)

// Codes the server sends to the apps. The apps translate them; the server never sends a sentence, and a plugin never
// writes text the user reads.
const (
	CodeTimeout       = "plugin_timeout"
	CodeError         = "plugin_error"
	CodeInvalidOutput = "plugin_invalid_output"
	CodeDisabled      = "plugin_disabled"
	CodeUnavailable   = "upstream_unavailable"
	CodeNotFound      = "upstream_not_found"
	CodeBlocked       = "upstream_blocked"
	CodeBadInput      = "plugin_bad_input"
	CodeUnsupported   = "plugin_unsupported"
)

const (
	SourcePlugin   = "plugin"
	SourceUpstream = "upstream"
)

// Error is a failure blamed on a plugin or on the site behind it, never on the server. Detail is for admins and logs.
type Error struct {
	Code      string
	Source    string
	Retryable bool
	Function  string
	Detail    string
	Plugin    Ref
}

type Ref struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s %s %s: %s: %s", e.Plugin.ID, e.Plugin.Version, e.Function, e.Code, e.Detail)
}

func (e *Error) Status() int {
	switch e.Code {
	case CodeNotFound:
		return http.StatusNotFound
	case CodeBadInput, CodeUnsupported:
		return http.StatusBadRequest
	case CodeTimeout:
		return http.StatusGatewayTimeout
	case CodeDisabled, CodeUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusBadGateway
}

// countsAgainst says whether the failure is the plugin's own fault and should move its breaker. A missing video or a
// site that is down is not.
func (e *Error) countsAgainst() bool {
	return e.Source == SourcePlugin && e.Code != CodeBadInput && e.Code != CodeUnsupported && e.Code != CodeDisabled
}

func pluginErr(ref Ref, fn, code, detail string) *Error {
	return &Error{Code: code, Source: SourcePlugin, Retryable: code == CodeTimeout || code == CodeDisabled, Function: fn, Detail: detail, Plugin: ref}
}

func fromReport(ref Ref, fn string, r *PluginReport) *Error {
	e := &Error{Source: SourceUpstream, Function: fn, Detail: r.Detail, Plugin: ref}
	switch r.Code {
	case ReportNotFound:
		e.Code = CodeNotFound
	case ReportBlocked:
		e.Code = CodeBlocked
	case ReportUnavailable:
		e.Code, e.Retryable = CodeUnavailable, true
	case ReportBadInput:
		e.Code, e.Source = CodeBadInput, SourcePlugin
	case ReportUnsupported:
		e.Code, e.Source = CodeUnsupported, SourcePlugin
	default:
		return pluginErr(ref, fn, CodeInvalidOutput, fmt.Sprintf("error.code: %q is not a protocol error code", r.Code))
	}
	return e
}

// AsError returns the plugin error inside err, if any.
func AsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}
