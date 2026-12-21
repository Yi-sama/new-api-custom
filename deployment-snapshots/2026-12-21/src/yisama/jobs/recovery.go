package jobs

const (
	UncertainRecheckSeconds = 300
	UncertainBatchSize      = 100

	interrupted = "submission was interrupted; do not submit it again until checked"
)

// RecoveryPaused stops routine checks only after one observation at or past
// the deadline. Missing creation times cannot establish a deadline.
func RecoveryPaused(status string, createdAt, updatedAt, now, timeoutSeconds int64) bool {
	return status == Uncertain && timeoutSeconds > 0 && createdAt > 0 &&
		createdAt <= now-timeoutSeconds && updatedAt >= createdAt+timeoutSeconds
}

// Recovery uses only already recorded evidence. It must not allocate a new
// attempt, even if the prior attempt has since been refunded.
type Recovery struct {
	Status string
	Error  string
	TaskID string
}

func (before Recovery) MissingVideo(rejection string) (status, message string) {
	if rejection != "" {
		return Failed, rejection
	}
	if before.Status == Uncertain {
		return Uncertain, before.Error
	}
	return Uncertain, interrupted
}

// A structured image error is saved immediately. A newly identified processing
// failure is more specific than a previous uncertain message.
func (before Recovery) ImageFailure(rejection, processingError string) (status, message string) {
	if rejection != "" {
		return Failed, rejection
	}
	if processingError != "" {
		return Uncertain, processingError
	}
	if before.Status == Uncertain {
		return Uncertain, before.Error
	}
	return Uncertain, unconfirmed
}

// A complete image can be recovered without a completion marker. The marker
// alone only justifies retrying storage when the captured response exists.
func CapturedImage(responseErr, markerErr, storageErr error) (status, message string) {
	if responseErr != nil {
		return Uncertain, interrupted
	}
	if storageErr == nil {
		return Succeeded, ""
	}
	if markerErr != nil {
		return Uncertain, interrupted
	}
	return Submitted, "image generated; result storage is pending"
}

// Update preserves the original uncertainty reason and advances the cooldown
// even if nothing changed. Other identical observations need no write.
func (before Recovery) Update(after Recovery) (message string, save bool) {
	if before.Status == Uncertain {
		if after.Status == Uncertain {
			return before.Error, true
		}
		return after.Error, true
	}
	return after.Error, before != after
}
