package client

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIErrorUserMessageGuidance(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		code       string
		message    string
		wantAdvice string
	}{
		{
			name:       "TLS required by policy",
			status:     http.StatusBadRequest,
			code:       "InvalidParameter",
			message:    "Your organization's security policy requires TLS.",
			wantAdvice: "Set enable_mysql_ssl = true and enable_http_ssl = true in the warehouse configuration.",
		},
		{
			name:       "TLS engine version unavailable",
			status:     http.StatusBadRequest,
			code:       "InvalidParameter",
			message:    "Your organization's security policy requires TLS. The selected warehouse version is unavailable.",
			wantAdvice: "Select an available warehouse engine version that supports TLS on the selected cloud provider.",
		},
		{
			name:       "TLS unsupported by engine and cloud provider",
			status:     http.StatusBadRequest,
			code:       "InvalidParameter",
			message:    "Your organization's security policy requires TLS. The selected warehouse version does not support TLS on this cloud provider.",
			wantAdvice: "Select a warehouse engine version and cloud provider combination that supports TLS and HTTPS.",
		},
		{
			name:       "KMS cross-account role needs permissions",
			status:     http.StatusBadRequest,
			code:       "InvalidParameter",
			message:    "Cross-Account Role lacks permission to read KMS key policy, please add kms:DescribeKey, kms:ListKeyPolicies and kms:GetKeyPolicy permissions",
			wantAdvice: "Check the AWS cross-account role used by the BYOC credential and grant it the KMS key policy read permissions listed by the service.",
		},
		{
			name:       "KMS key policy needs permissions",
			status:     http.StatusBadRequest,
			code:       "InvalidParameter",
			message:    "kms key policy does not grant required permissions, keyArn: arn:aws:kms:us-east-1:111122223333:key/example",
			wantAdvice: "Check that the KMS key policy grants the AWS roles used by the BYOC credential the permissions required to use this key.",
		},
		{
			name:    "KMS check failure keeps the original message",
			status:  http.StatusBadRequest,
			code:    "InvalidParameter",
			message: "kms key policy cannot be checked, keyArn: arn:aws:kms:us-east-1:111122223333:key/example",
		},
		{
			name:       "duplicate key name public code",
			status:     http.StatusConflict,
			code:       "EncryptionKeyNameConflict",
			message:    "Duplicate registration name.",
			wantAdvice: "Choose a different name for the encryption key registration.",
		},
		{
			name:       "duplicate key returned by Manager",
			status:     http.StatusBadRequest,
			code:       "InvalidParameter",
			message:    "Encryption key name already exists in organization",
			wantAdvice: "Choose a different name for the encryption key registration.",
		},
		{
			name:       "VeloDB resource access denied",
			status:     http.StatusForbidden,
			code:       "AccessForbidden",
			message:    "User not authorized to operate on the specified resource.",
			wantAdvice: "Permission denied — check that your API key has the required permissions.",
		},
		{
			name:       "API key lacks a scope",
			status:     http.StatusForbidden,
			code:       "InsufficientScope",
			message:    "The API key does not have sufficient scope.",
			wantAdvice: "Permission denied — check that your API key has the required permissions.",
		},
		{
			name:       "invalid VeloDB API key",
			status:     http.StatusUnauthorized,
			code:       "Unauthorized.InvalidApiKey",
			message:    "The API key is missing or invalid.",
			wantAdvice: "Authentication failed — verify your api_key is correct and not expired.",
		},
		{
			name:       "operation in progress",
			status:     http.StatusConflict,
			code:       "OperationConflict",
			message:    "An operation is in progress.",
			wantAdvice: "Check the reported resource state. If another operation is in progress, wait for it to finish before re-running terraform apply.",
		},
		{
			name:    "unclassified forbidden error",
			status:  http.StatusForbidden,
			message: "Access denied by upstream service.",
		},
		{
			name:    "unclassified conflict",
			status:  http.StatusConflict,
			message: "Conflict with an existing resource.",
		},
		{
			name:    "service unavailable",
			status:  http.StatusServiceUnavailable,
			code:    "ServiceUnavailable",
			message: "The service is temporarily unavailable.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			recorder.WriteHeader(tc.status)
			if err := json.NewEncoder(recorder).Encode(map[string]string{
				"code": tc.code, "message": tc.message, "requestId": "server-request-id",
			}); err != nil {
				t.Fatal(err)
			}
			err := parseResponse[struct{}](recorder.Result(), nil)
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("parseResponse returned %v, want APIError", err)
			}
			want := (&APIError{StatusCode: tc.status, Code: tc.code, Message: tc.message, RequestID: "server-request-id"}).Error()
			if tc.wantAdvice != "" {
				want += "\n\n" + tc.wantAdvice
			}
			if got := apiErr.UserMessage(); got != want {
				t.Fatalf("UserMessage() = %q, want %q", got, want)
			}
		})
	}
}
