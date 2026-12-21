// Package jobs owns Studio submission and recovery decisions, without storage or billing access.
package jobs

import (
	"fmt"
	"strings"
)

const (
	Queued    = "queued"
	Running   = "running"
	Submitted = "submitted"
	Succeeded = "succeeded"
	Failed    = "failed"
	Uncertain = "uncertain"

	maxAttempts = 3
	unconfirmed = "upstream submission could not be confirmed; do not automatically resubmit"
)

type Attempt struct {
	JobID      string
	RetryCount int
}

// RequestID must identify the same wallet hold on repeated lookups. A refunded
// hold cannot be reopened, so only a new attempt gets a new billing identity.
func (a Attempt) RequestID() string {
	if a.RetryCount <= 0 {
		return a.JobID
	}
	suffix := fmt.Sprintf("-r%d", a.RetryCount+1)
	id := a.JobID
	if len(id)+len(suffix) > 64 {
		id = id[:64-len(suffix)]
	}
	return id + suffix
}

// SubmissionFailure describes a live, attempted submission, never a recovered
// receipt. Only a confirmed refund and no HTTP reply can permit a new attempt.
type SubmissionFailure struct {
	Refunded        bool
	HTTPStatus      int
	CaptureErr      error
	Rejection       string
	ProcessingError string
}

func (a Attempt) FailedSubmission(f SubmissionFailure) (status, message string) {
	if f.CaptureErr != nil {
		if f.Refunded && f.HTTPStatus == 0 && a.RetryCount+1 < maxAttempts {
			return Queued, ""
		}
		return Uncertain, "studio could not store the generation response; generation outcome is unconfirmed; do not automatically resubmit"
	}
	if f.Rejection != "" {
		return Failed, f.Rejection
	}
	if f.ProcessingError != "" {
		return Uncertain, f.ProcessingError
	}
	return Uncertain, unconfirmed
}

// ProcessingError describes local decoding failures without exposing the payload
// or claiming that the upstream rejected the generation.
func ProcessingError(code, message string) string {
	const suffix = "; generation outcome is unconfirmed; do not automatically resubmit"
	switch code {
	case "read_response_body_failed":
		if strings.Contains(message, "upstream response body exceeds studio limit") ||
			message == "http: request body too large" {
			return "upstream response exceeded the studio response limit" + suffix
		}
		return "upstream response could not be read" + suffix
	case "bad_response_body":
		return "upstream response could not be decoded" + suffix
	}
	return ""
}
