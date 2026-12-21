package service

import (
	"errors"
	"math"

	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

func sendSubscriptionQuotaNotify(relayInfo *relaycommon.RelayInfo, sendEmail func(string, dto.Notify) error) error {
	if relayInfo == nil || relayInfo.SubscriptionId <= 0 {
		return nil
	}
	setting := relayInfo.UserSetting
	limit, enabled := quotaReminderThreshold(setting)
	if !enabled || limit <= 0 || math.IsNaN(limit) {
		return nil
	}
	// The aggregate is integral. A remaining balance of 34 is below 34.5.
	threshold := int64(math.MaxInt64)
	if limit < math.MaxInt64 {
		threshold = int64(math.Ceil(limit))
	}
	warning, err := model.GetSubscriptionQuotaWarning(relayInfo.UserId, relayInfo.SubscriptionId, threshold)
	if err != nil || warning == nil {
		return err
	}

	// Non-email transports warn on the drop across the aggregate threshold.
	// Email uses the durable grant cycle instead, so a refused attempt can
	// still be delivered on a later charge while the balance remains low.
	email := setting.NotifyType == "" || setting.NotifyType == dto.NotifyTypeEmail
	if !email && relayInfo.SubscriptionPreConsumed+relayInfo.SubscriptionPostDelta < threshold-warning.Remaining {
		return nil
	}
	prompt := i18n.Translate(setting.Language, i18n.MsgNotifySubscriptionQuotaLowTitle)
	content, values := quotaNotifyContent(setting.Language, setting.NotifyType, prompt, logger.FormatQuota(int(warning.Remaining)))
	data := dto.NewNotify(dto.NotifyTypeQuotaExceed, prompt, content, values)
	if !email {
		return NotifyUser(relayInfo.UserId, relayInfo.UserEmail, setting, data)
	}

	var record *model.QuotaNotificationRecord
	delivery := &emailNotificationDelivery{
		send: sendEmail,
		beforeSend: func(data *dto.Notify) (bool, error) {
			var current *model.SubscriptionQuotaWarning
			var err error
			record, current, err = model.ClaimSubscriptionQuotaNotification(relayInfo.UserId, relayInfo.SubscriptionId, threshold)
			if err != nil || record == nil {
				return false, err
			}
			if current.Remaining != warning.Remaining {
				data.Content, data.Values = quotaNotifyContent(setting.Language, setting.NotifyType, prompt, logger.FormatQuota(int(current.Remaining)))
			}
			return true, nil
		},
	}
	err = notifyUser(relayInfo.UserId, relayInfo.UserEmail, setting, data, delivery)
	if record != nil {
		// Never release after entering the transport, including errors or a failed
		// outcome update: SMTP may already have accepted the message.
		err = errors.Join(err, model.FinishQuotaNotification(record.Id, record.AttemptId, err == nil))
	}
	return err
}
