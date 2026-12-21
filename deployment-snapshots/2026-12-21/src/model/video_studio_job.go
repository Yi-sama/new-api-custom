package model

import (
	"encoding/json"
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	studiojobs "github.com/QuantumNous/new-api/yisama/jobs"
	"gorm.io/gorm"
)

const SystemTaskTypeVideoStudio = "video_studio_jobs"

const (
	StudioJobQueued    = studiojobs.Queued
	StudioJobRunning   = studiojobs.Running
	StudioJobSubmitted = studiojobs.Submitted
	StudioJobSucceeded = studiojobs.Succeeded
	StudioJobFailed    = studiojobs.Failed
	StudioJobUncertain = studiojobs.Uncertain
)

// Input and media live in VIDEO_STUDIO_DATA_DIR, never in a public static tree.
// RequestID is user-scoped so retransmitting an accepted request cannot bill twice.
type StudioJob struct {
	ID          string          `json:"id" gorm:"type:varchar(64);primaryKey"`
	UserID      int             `json:"-" gorm:"uniqueIndex:idx_studio_request;index:idx_studio_history"`
	RequestID   string          `json:"request_id" gorm:"type:varchar(64);uniqueIndex:idx_studio_request"`
	Kind        string          `json:"kind" gorm:"type:varchar(16)"`
	Operation   string          `json:"operation" gorm:"type:varchar(32)"`
	Group       string          `json:"group" gorm:"type:varchar(64)"`
	Model       string          `json:"model" gorm:"type:varchar(191)"`
	Prompt      string          `json:"prompt" gorm:"type:text"`
	Parameters  json.RawMessage `json:"parameters" gorm:"type:text;serializer:json"`
	Status      string          `json:"status" gorm:"type:varchar(16);index"`
	CreatedAt   int64           `json:"created_at" gorm:"index:idx_studio_history"`
	UpdatedAt   int64           `json:"updated_at"`
	Error       string          `json:"error,omitempty" gorm:"type:text"`
	TaskID      string          `json:"task_id,omitempty" gorm:"type:varchar(64)"`
	ContentType string          `json:"-" gorm:"type:text"`
	Fingerprint string          `json:"-" gorm:"type:varchar(64)"`
	RunnerTask  string          `json:"-" gorm:"type:varchar(64)"`
	// RetryCount counts automatic resubmissions after a refunded, unconfirmed
	// attempt. It is server-side state and never sent to clients.
	RetryCount int `json:"-" gorm:"not null;default:0"`
}

func FindStudioJob(userID int, id string) (*StudioJob, error) {
	var job StudioJob
	err := DB.Where("user_id = ? AND id = ?", userID, id).First(&job).Error
	return &job, err
}

func FindStudioJobRequest(userID int, requestID string) (*StudioJob, error) {
	var job StudioJob
	err := DB.Where("user_id = ? AND request_id = ?", userID, requestID).First(&job).Error
	return &job, err
}

func CreateStudioJob(job *StudioJob) (*StudioJob, bool, error) {
	if err := DB.Create(job).Error; err != nil {
		existing, lookupErr := FindStudioJobRequest(job.UserID, job.RequestID)
		if lookupErr == nil {
			return existing, false, nil
		}
		return nil, false, err
	}
	return job, true, nil
}

func ListStudioJobs(userID int, kind string, page *common.PageInfo) ([]StudioJob, int64, error) {
	query := DB.Model(&StudioJob{}).Where("user_id = ?", userID)
	if kind != "" {
		query = query.Where("kind = ?", kind)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	jobs := make([]StudioJob, 0)
	err := query.Order("created_at desc, id desc").Offset(page.GetStartIdx()).Limit(page.GetPageSize()).Find(&jobs).Error
	return jobs, total, err
}

func studioRecoveryTimeoutSeconds() int64 {
	return int64(max(0, constant.TaskTimeoutMinutes)) * 60
}

// StudioRecoveryPaused is a polling hint from the saved job alone. A late
// terminal native task can still wake the runner without a client polling.
func StudioRecoveryPaused(job *StudioJob) bool {
	return job != nil && studiojobs.RecoveryPaused(job.Status, job.CreatedAt, job.UpdatedAt, common.GetTimestamp(), studioRecoveryTimeoutSeconds())
}

func eligibleUncertainStudioJobs() *gorm.DB {
	now := common.GetTimestamp()
	recheckBefore := now - studiojobs.UncertainRecheckSeconds
	query := DB.Where("status = ?", StudioJobUncertain)
	timeout := studioRecoveryTimeoutSeconds()
	if timeout <= 0 {
		return query.Where("updated_at <= ?", recheckBefore)
	}

	// Mirror RecoveryPaused before applying the batch limit, but allow new
	// terminal evidence for this user's task through the same cooldown.
	terminal := DB.Model(&Task{}).Select("1").
		Where("tasks.task_id = studio_jobs.task_id AND tasks.user_id = studio_jobs.user_id").
		Where("tasks.status IN ?", []TaskStatus{TaskStatusSuccess, TaskStatusFailure})
	return query.Where("(updated_at IS NULL OR updated_at <= ?)", recheckBefore).
		Where(`(created_at IS NULL OR created_at <= 0 OR created_at > ? OR updated_at IS NULL
			OR updated_at < created_at + ? OR (task_id <> '' AND EXISTS (?)))`, now-timeout, timeout, terminal)
}

func HasPendingStudioJobs() bool {
	var job StudioJob
	result := DB.Select("id").Where("status IN ?", []string{StudioJobQueued, StudioJobRunning, StudioJobSubmitted}).
		Or(eligibleUncertainStudioJobs()).Limit(1).Find(&job)
	return result.Error == nil && result.RowsAffected > 0
}

func UnfinishedStudioJobs() ([]StudioJob, error) {
	var jobs []StudioJob
	if err := DB.Where("status IN ?", []string{StudioJobRunning, StudioJobSubmitted}).Order("created_at, id").Find(&jobs).Error; err != nil {
		return nil, err
	}
	// Evidence-only reconciliation is bounded and cooled down; it never makes
	// uncertain submissions eligible for ClaimStudioJob.
	var uncertain []StudioJob
	err := eligibleUncertainStudioJobs().
		Order("updated_at, id").Limit(studiojobs.UncertainBatchSize).Find(&uncertain).Error
	return append(jobs, uncertain...), err
}

type StudioJobFilter struct {
	Kind         string
	Group        string
	Model        string
	Models       []string
	ExcludeRoute bool
}

func (f StudioJobFilter) Matches(job StudioJobFilter) bool {
	if f.Kind != job.Kind {
		return false
	}
	if f.Group == "" && f.Model == "" && len(f.Models) == 0 {
		return true
	}
	models := f.Models
	if len(models) == 0 {
		models = []string{f.Model}
	}
	matches := false
	for _, imageModel := range models {
		if imageModel == job.Model {
			matches = f.Group == job.Group
			break
		}
	}
	return matches != f.ExcludeRoute
}

func ClaimStudioJob(runnerTask string, filters ...StudioJobFilter) (*StudioJob, error) {
	var job StudioJob
	query := DB.Where("status = ?", StudioJobQueued)
	if len(filters) > 0 {
		filter := filters[0]
		query = query.Where("kind = ?", filter.Kind)
		if filter.Group != "" || filter.Model != "" || len(filter.Models) > 0 {
			models := filter.Models
			if len(models) == 0 {
				models = []string{filter.Model}
			}
			if filter.ExcludeRoute {
				query = query.Where("("+commonGroupCol+" <> ? OR model NOT IN ?)", filter.Group, models)
			} else {
				query = query.Where(commonGroupCol+" = ? AND model IN ?", filter.Group, models)
			}
		}
	}
	if err := query.Order("created_at, id").First(&job).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	now := common.GetTimestamp()
	result := DB.Model(&StudioJob{}).Where("id = ? AND status = ?", job.ID, StudioJobQueued).
		Updates(map[string]any{"status": StudioJobRunning, "runner_task": runnerTask, "updated_at": now})
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	job.Status, job.RunnerTask, job.UpdatedAt = StudioJobRunning, runnerTask, now
	return &job, nil
}

// StudioJobAttemptRefunded reports whether the pre-consumed quota for one studio
// attempt was handed back. A missing record means no verifiable charge happened,
// so it is not counted as refunded and the attempt stays unconfirmed.
func StudioJobAttemptRefunded(requestID string, userID int) bool {
	if requestID == "" {
		return false
	}
	var wallet WalletPreConsumeRecord
	if err := DB.Where("request_id = ? AND user_id = ?", requestID, userID).First(&wallet).Error; err == nil {
		return wallet.Status == "refunded"
	}
	var subscription SubscriptionPreConsumeRecord
	if err := DB.Where("request_id = ? AND user_id = ?", requestID, userID).First(&subscription).Error; err == nil {
		return subscription.Status == "refunded"
	}
	return false
}

// RecoverStudioImageRefund is only for the runner's private, pre-settlement
// failure receipt. Never use a missing image or an old balance as evidence.
func RecoverStudioImageRefund(job *StudioJob, receipt string) error {
	if job == nil || job.ID == "" || job.UserID <= 0 || job.Kind != "image" ||
		receipt != (studiojobs.Attempt{JobID: job.ID, RetryCount: job.RetryCount}).RequestID() {
		return errors.New("invalid image delivery receipt")
	}
	var wallet WalletPreConsumeRecord
	found := DB.Where("request_id = ?", receipt).Limit(1).Find(&wallet)
	if found.Error != nil {
		return found.Error
	}
	if found.RowsAffected != 0 && (wallet.UserId != job.UserID ||
		(wallet.Status != walletPreConsumePending && wallet.Status != walletPreConsumeRefunded)) {
		return errors.New("image delivery receipt conflicts with wallet hold")
	}
	// Split charges have a single subscription root. It owns the wallet
	// allocation too, so never refund that portion independently.
	var sub SubscriptionPreConsumeRecord
	root := DB.Where("request_id = ?", receipt).Limit(1).Find(&sub)
	if root.Error != nil {
		return root.Error
	}
	if root.RowsAffected > 0 {
		if sub.UserId != job.UserID {
			return errors.New("image delivery receipt owner conflict")
		}
		if sub.Status == "refunded" && wallet.Status != walletPreConsumePending {
			return nil
		}
		if sub.Status != "consumed" {
			return errors.New("image delivery receipt conflicts with subscription hold")
		}
		_, err := resizeSubscriptionCharge(receipt, job.UserID, 0, false, false, false, true)
		return err
	}
	if wallet.Status == walletPreConsumePending {
		return RefundWalletPreConsume(receipt, job.UserID)
	}
	return nil
}

func SaveStudioJobState(job *StudioJob) error {
	job.UpdatedAt = common.GetTimestamp()
	return DB.Model(&StudioJob{}).Where("id = ? AND runner_task = ?", job.ID, job.RunnerTask).
		Where("status <> ?", StudioJobSucceeded).
		Updates(map[string]any{"status": job.Status, "error": job.Error, "task_id": job.TaskID, "retry_count": job.RetryCount, "updated_at": job.UpdatedAt}).Error
}
