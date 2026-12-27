// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package wcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const vapiErrorPrefix = "com.vmware.vapi.std.errors."

// ResponseError is implemented by errors that carry the raw response of a
// failed WCP/vCenter API call, regardless of whether the call went through
// DCLI or VAPI. Response() contains "Server error: com.vmware.vapi.std.errors.<Type>"
// so callers can match on the VAPI error type.
type ResponseError interface {
	error
	Response() string
}

// VAPIError is the error returned by the VAPI backed client for a non-2xx
// response.
type VAPIError struct {
	Method     string
	URL        string
	StatusCode int
	// Type is the VAPI error type, ex. NOT_FOUND.
	Type string
	// Body is the raw response body.
	Body string
}

var _ ResponseError = (*VAPIError)(nil)

func (e *VAPIError) Error() string {
	return fmt.Sprintf("%s %s: %d %s: %s", e.Method, e.URL, e.StatusCode, e.Type, e.Body)
}

// Response returns the response in the form DCLI prints server errors so the
// same substring checks work against either backend.
func (e *VAPIError) Response() string {
	return fmt.Sprintf("Server error: %s%s: %s", vapiErrorPrefix, vapiErrorName(e.Type), e.Body)
}

func newVAPIError(method, url string, status int, body []byte) *VAPIError {
	e := &VAPIError{
		Method:     method,
		URL:        url,
		StatusCode: status,
		Body:       strings.TrimSpace(string(body)),
	}

	var parsed struct {
		ErrorType string `json:"error_type"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.ErrorType != "" {
		e.Type = parsed.ErrorType
	} else {
		e.Type = errorTypeFromStatus(status)
	}

	return e
}

func errorTypeFromStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "INVALID_ARGUMENT"
	case http.StatusUnauthorized:
		return "UNAUTHENTICATED"
	case http.StatusForbidden:
		return "UNAUTHORIZED"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusConflict:
		return "RESOURCE_IN_USE"
	case http.StatusServiceUnavailable:
		return "SERVICE_UNAVAILABLE"
	default:
		return "INTERNAL_SERVER_ERROR"
	}
}

// vapiErrorName converts NOT_FOUND to NotFound.
func vapiErrorName(t string) string {
	var b strings.Builder

	for _, part := range strings.Split(t, "_") {
		if part == "" {
			continue
		}

		b.WriteString(part[:1] + strings.ToLower(part[1:]))
	}

	return b.String()
}

func hasVAPIErrorType(err error, name string) bool {
	var respErr ResponseError
	if !errors.As(err, &respErr) {
		return false
	}

	return strings.Contains(respErr.Response(), vapiErrorPrefix+name)
}

// IsNotFound returns true if err is a VAPI NotFound error from either backend.
func IsNotFound(err error) bool { return hasVAPIErrorType(err, "NotFound") }

// IsAlreadyExists returns true if err is a VAPI AlreadyExists error from
// either backend.
func IsAlreadyExists(err error) bool { return hasVAPIErrorType(err, "AlreadyExists") }
