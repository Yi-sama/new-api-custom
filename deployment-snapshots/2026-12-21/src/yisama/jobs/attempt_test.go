package jobs

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDuplicateAttemptKeepsBillingIdentity(t *testing.T) {
	id := strings.Repeat("a", 64)
	first := Attempt{JobID: id}
	assert.Equal(t, id, first.RequestID())
	assert.Equal(t, id, Attempt{JobID: id, RetryCount: -1}.RequestID())
	assert.Equal(t, "studio_demo-r2", Attempt{JobID: "studio_demo", RetryCount: 1}.RequestID())

	retry := Attempt{JobID: id, RetryCount: 1}
	require.Equal(t, strings.Repeat("a", 61)+"-r2", retry.RequestID())
	duplicate := Attempt{JobID: id, RetryCount: 1}
	assert.Equal(t, retry.RequestID(), duplicate.RequestID())
	last := Attempt{JobID: id, RetryCount: 2}
	assert.Equal(t, strings.Repeat("a", 61)+"-r3", last.RequestID())
	assert.NotEqual(t, retry.RequestID(), last.RequestID())
}

func TestOnlyRefundedUnknownAttemptsCanReplay(t *testing.T) {
	captureErr := errors.New("private storage details")
	const storageMessage = "studio could not store the generation response; generation outcome is unconfirmed; do not automatically resubmit"
	const pendingMessage = "upstream submission could not be confirmed; do not automatically resubmit"
	for _, tc := range []struct {
		name    string
		retries int
		failure SubmissionFailure
		status  string
		message string
	}{
		{"first refund", 0, SubmissionFailure{Refunded: true, CaptureErr: captureErr}, "queued", ""},
		{"second refund", 1, SubmissionFailure{Refunded: true, CaptureErr: captureErr}, "queued", ""},
		{"attempts exhausted", 2, SubmissionFailure{Refunded: true, CaptureErr: captureErr}, "uncertain", storageMessage},
		{"refund unverified", 0, SubmissionFailure{CaptureErr: captureErr}, "uncertain", storageMessage},
		{"capture failed after reply", 0, SubmissionFailure{Refunded: true, HTTPStatus: http.StatusOK, CaptureErr: captureErr}, "uncertain", storageMessage},
		{"no capture error", 0, SubmissionFailure{Refunded: true}, "uncertain", pendingMessage},
		{"gateway failure", 0, SubmissionFailure{Refunded: true, HTTPStatus: http.StatusBadGateway}, "uncertain", pendingMessage},
		{"explicit rejection", 0, SubmissionFailure{Refunded: true, HTTPStatus: http.StatusBadRequest, Rejection: "invalid resolution"}, "failed", "invalid resolution"},
		{"processing failure", 0, SubmissionFailure{Refunded: true, HTTPStatus: http.StatusBadGateway, ProcessingError: "unconfirmed decoding failure"}, "uncertain", "unconfirmed decoding failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempt := Attempt{JobID: "studio_demo", RetryCount: tc.retries}
			status, message := attempt.FailedSubmission(tc.failure)
			require.Equal(t, tc.status, status)
			assert.Equal(t, tc.message, message)
		})
	}
}

func TestProcessingErrorDoesNotExposeProviderDetails(t *testing.T) {
	const suffix = "; generation outcome is unconfirmed; do not automatically resubmit"
	assert.Equal(t, "upstream response exceeded the studio response limit"+suffix,
		ProcessingError("read_response_body_failed", "private: upstream response body exceeds studio limit"))
	assert.Equal(t, "upstream response exceeded the studio response limit"+suffix,
		ProcessingError("read_response_body_failed", "http: request body too large"))
	assert.Equal(t, "upstream response could not be read"+suffix, ProcessingError("read_response_body_failed", "private"))
	assert.Equal(t, "upstream response could not be decoded"+suffix, ProcessingError("bad_response_body", "private"))
	assert.Empty(t, ProcessingError("unknown_error", "private"))
}
