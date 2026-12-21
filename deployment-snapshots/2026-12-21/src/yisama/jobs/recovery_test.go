package jobs

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecoveryPausedOnlyAfterDeadlineCheck(t *testing.T) {
	const createdAt, timeout = 1_000, 600
	const deadline = createdAt + timeout
	assert.False(t, RecoveryPaused(Uncertain, createdAt, deadline-1, deadline+300, timeout))
	assert.True(t, RecoveryPaused(Uncertain, createdAt, deadline, deadline, timeout))
	assert.False(t, RecoveryPaused(Uncertain, createdAt, deadline, deadline-1, timeout))
	assert.False(t, RecoveryPaused(Uncertain, 0, deadline, deadline, timeout))
	for _, disabled := range []int64{0, -1} {
		assert.False(t, RecoveryPaused(Uncertain, createdAt, deadline, deadline, disabled))
	}
	for _, status := range []string{Queued, Running, Submitted, Failed, Succeeded} {
		assert.False(t, RecoveryPaused(status, createdAt, deadline, deadline, timeout), status)
	}
}

func TestLateVideoEvidenceNeverRequeues(t *testing.T) {
	claimed := Recovery{Status: "running", TaskID: "preallocated"}
	status, message := claimed.MissingVideo("")
	require.Equal(t, "uncertain", status)
	assert.Equal(t, "submission was interrupted; do not submit it again until checked", message)

	before := Recovery{Status: "uncertain", Error: "original reason", TaskID: claimed.TaskID}
	status, message = before.MissingVideo("")
	assert.Equal(t, "uncertain", status)
	assert.Equal(t, "original reason", message)
	status, message = before.MissingVideo("selected video model is unavailable upstream")
	assert.Equal(t, "failed", status)
	assert.Equal(t, "selected video model is unavailable upstream", message)
}

func TestRepeatedRecoveryAndLateCompletion(t *testing.T) {
	before := Recovery{Status: "uncertain", Error: "original reason", TaskID: "stored-id"}
	message, save := before.Update(Recovery{Status: "uncertain", Error: "generic interruption", TaskID: before.TaskID})
	require.True(t, save, "refresh the cooldown without losing the original reason")
	assert.Equal(t, before.Error, message)

	message, save = before.Update(Recovery{Status: "succeeded", TaskID: before.TaskID})
	require.True(t, save)
	assert.Empty(t, message)
	submitted := Recovery{Status: "submitted", TaskID: before.TaskID}
	_, save = submitted.Update(submitted)
	assert.False(t, save, "duplicate observations do not rewrite a submitted job")
	_, save = submitted.Update(Recovery{Status: "submitted", TaskID: "late-id"})
	assert.True(t, save, "a changed native task identity must be saved")
	message, save = submitted.Update(Recovery{Status: "submitted", Error: "storage pending", TaskID: before.TaskID})
	require.True(t, save, "a storage failure must be saved even when the task and status are unchanged")
	assert.Equal(t, "storage pending", message)
}

func TestImageFailurePreservesOrRefinesUncertainty(t *testing.T) {
	running := Recovery{Status: "running"}
	status, message := running.ImageFailure("", "")
	require.Equal(t, "uncertain", status)
	assert.Equal(t, "upstream submission could not be confirmed; do not automatically resubmit", message)

	before := Recovery{Status: "uncertain", Error: "original reason"}
	status, message = before.ImageFailure("", "")
	assert.Equal(t, "uncertain", status)
	assert.Equal(t, "original reason", message)
	status, message = before.ImageFailure("", "response could not be decoded")
	assert.Equal(t, "uncertain", status)
	assert.Equal(t, "response could not be decoded", message)
	status, message = before.ImageFailure("confirmed rejection", "")
	assert.Equal(t, "failed", status)
	assert.Equal(t, "confirmed rejection", message)
}

func TestImageRecoveryIsStorageOnly(t *testing.T) {
	missing := errors.New("missing file")
	storage := errors.New("storage unavailable")
	const interruptedMessage = "submission was interrupted; do not submit it again until checked"
	for _, tc := range []struct {
		name                      string
		response, marker, storage error
		status, message           string
	}{
		{"marker but no response", missing, nil, nil, "uncertain", interruptedMessage},
		{"complete response without marker", nil, missing, nil, "succeeded", ""},
		{"incomplete response without marker", nil, missing, storage, "uncertain", interruptedMessage},
		{"storage retry after completion", nil, nil, storage, "submitted", "image generated; result storage is pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, message := CapturedImage(tc.response, tc.marker, tc.storage)
			require.Equal(t, tc.status, status)
			assert.Equal(t, tc.message, message)
		})
	}
}
