package client

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// APIError represents a non-success API response.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	RequestID  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error %d [%s]: %s (requestId=%s)", e.StatusCode, e.Code, e.Message, e.RequestID)
}

// UserMessage preserves the API error and adds recovery guidance when the cause is known.
func (e *APIError) UserMessage() string {
	if guidance := e.recoveryGuidance(); guidance != "" {
		return e.Error() + "\n\n" + guidance
	}
	return e.Error()
}

func (e *APIError) recoveryGuidance() string {
	if e.Code == "EncryptionKeyNameConflict" {
		return "Choose a different name for the encryption key registration."
	}
	// The Management API currently forwards these business failures under
	// generic public codes. Match specific service messages before status-based advice.
	switch e.StatusCode {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusConflict:
		if guidance := securityErrorGuidance(e.Message); guidance != "" {
			return guidance
		}
	}
	switch {
	case e.StatusCode == http.StatusAccepted:
		return "The request is still processing and its outcome is not confirmed. Inspect the resource and request ID before retrying; a new apply may send a new request ID."
	case e.StatusCode == http.StatusUnauthorized:
		return "Authentication failed — verify your api_key is correct and not expired."
	case e.StatusCode == http.StatusForbidden && (e.Code == "AccessForbidden" || e.Code == "InsufficientScope"):
		return "Permission denied — check that your API key has the required permissions."
	case e.StatusCode == http.StatusNotFound:
		return "Resource not found — verify the resource ID exists and has not been deleted."
	case e.StatusCode == http.StatusConflict && e.Code == "OperationConflict":
		return "Check the reported resource state. If another operation is in progress, wait for it to finish before re-running terraform apply."
	case e.StatusCode == http.StatusTooManyRequests:
		return "Rate limited — too many API requests. Wait a moment and re-run terraform apply."
	case e.Code == "WarehouseNotFound" || e.Code == "ClusterNotFound":
		return "The resource no longer exists. Run terraform plan to refresh state."
	default:
		return ""
	}
}

func securityErrorGuidance(message string) string {
	message = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(message)), ".")
	const tlsRequired = "your organization's security policy requires tls"
	const kmsRoleDenied = "cross-account role lacks permission to read kms key policy"
	switch {
	case message == tlsRequired:
		return "Set enable_mysql_ssl = true and enable_http_ssl = true in the warehouse configuration."
	case message == tlsRequired+". the selected warehouse version is unavailable":
		return "Select an available warehouse engine version that supports TLS on the selected cloud provider."
	case message == tlsRequired+". the selected warehouse version does not support tls on this cloud provider",
		message == "the warehouse does not support tls or https":
		return "Select a warehouse engine version and cloud provider combination that supports TLS and HTTPS."
	case message == kmsRoleDenied, strings.HasPrefix(message, kmsRoleDenied+","):
		return "Check the AWS cross-account role used by the BYOC credential and grant it the KMS key policy read permissions listed by the service."
	case strings.HasPrefix(message, "kms key policy does not grant required permissions, keyarn:"):
		return "Check that the KMS key policy grants the AWS roles used by the BYOC credential the permissions required to use this key."
	case message == "encryption key name already exists in organization",
		message == "encryption key name already exists in the organization":
		return "Choose a different name for the encryption key registration."
	default:
		return ""
	}
}

func withRequestID(err error, req *http.Request) error {
	if err == nil || req == nil || req.Header.Get("RequestId") == "" {
		return err
	}
	requestID := req.Header.Get("RequestId")
	if apiErr, ok := err.(*APIError); ok {
		if apiErr.RequestID == "" {
			apiErr.RequestID = requestID
		}
		return err
	}
	return fmt.Errorf("%w (requestId=%s)", err, requestID)
}

// IsNotFound returns true if the error indicates the resource was not found.
func (e *APIError) IsNotFound() bool {
	return e.StatusCode == 404 ||
		e.Code == "WarehouseNotFound" ||
		e.Code == "ClusterNotFound"
}

// IsVirtualClusterNotFound identifies only the target virtual cluster, not its warehouse.
func (e *APIError) IsVirtualClusterNotFound() bool {
	return e.StatusCode == http.StatusNotFound && e.Code == "VirtualClusterNotFound"
}

// IsConflict returns true if the error indicates a conflict (e.g., idempotency).
func (e *APIError) IsConflict() bool {
	return e.StatusCode == 409
}

// IsRateLimited returns true if the error indicates rate limiting.
func (e *APIError) IsRateLimited() bool {
	return e.StatusCode == 429
}

// parseResponse reads an HTTP response and decodes the JSON body into result.
// It returns an APIError for non-2xx responses.
func parseResponse[T any](resp *http.Response, result *T) (err error) {
	// Closing a consumed response must not replace the API or decoding error.
	defer func() {
		_ = resp.Body.Close()
		err = withRequestID(err, resp.Request)
	}()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response body: %w", err)
	}

	if resp.StatusCode == http.StatusAccepted {
		var accepted struct {
			RequestID string `json:"requestId"`
			Data      struct {
				RequestID string `json:"requestId"`
				TaskID    string `json:"taskId"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &accepted)
		requestID := accepted.Data.RequestID
		if requestID == "" {
			requestID = accepted.RequestID
		}
		message := "the original idempotent request is still being processed"
		if accepted.Data.TaskID != "" {
			message += fmt.Sprintf(" (taskId=%s)", accepted.Data.TaskID)
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Code:       "IdempotencyProcessing",
			Message:    message,
			RequestID:  requestID,
		}
	}

	if resp.StatusCode >= 400 {
		var errResp struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(body, &errResp)
		return &APIError{
			StatusCode: resp.StatusCode,
			Code:       errResp.Code,
			Message:    errResp.Message,
			RequestID:  errResp.RequestID,
		}
	}

	if result != nil {
		if err := json.Unmarshal(body, result); err != nil {
			return fmt.Errorf("decoding response: %w", err)
		}
	}
	return nil
}
