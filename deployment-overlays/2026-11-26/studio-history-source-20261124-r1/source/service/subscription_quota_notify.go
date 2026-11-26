package service

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// sendEmail is nil in production; tests supply an in-process transport.
func sendSubscriptionQuotaNotify(relayInfo *relaycommon.RelayInfo, sendEmail func(string, dto.Notify) error) error {
	if relayInfo == nil || relayInfo.SubscriptionId <= 0 {
		return nil
	}
	threshold := int64(common.QuotaRemindThreshold)
	if relayInfo.UserSetting.QuotaWarningThreshold != 0 {
		threshold = int64(relayInfo.UserSetting.QuotaWarningThreshold)
	}
	warning, err := model.GetSubscriptionQuotaWarning(relayInfo.UserId, relayInfo.SubscriptionId, threshold)
	if err != nil || warning == nil {
		return err
	}

	// Keep each transport's existing format and behavior. Only subscription email
	// delivery uses the durable claim; other notification types are unaffected.
	prompt := "\u60a8\u7684\u8ba2\u9605\u989d\u5ea6\u5373\u5c06\u7528\u5c3d"
	topUpLink := PaymentReturnURL("/wallet")
	remaining := logger.FormatQuota(int(warning.Remaining))
	content := "{{value}}\uff0c\u5f53\u524d\u5269\u4f59\u989d\u5ea6\u4e3a {{value}}\uff0c\u4e3a\u4e86\u4e0d\u5f71\u54cd\u60a8\u7684\u4f7f\u7528\uff0c\u8bf7\u53ca\u65f6\u5145\u503c\u3002<br/>\u5145\u503c\u94fe\u63a5\uff1a<a href='{{value}}'>{{value}}</a>"
	values := []interface{}{prompt, remaining, topUpLink, topUpLink}
	switch relayInfo.UserSetting.NotifyType {
	case dto.NotifyTypeBark:
		content = "{{value}}\uff0c\u5269\u4f59\u989d\u5ea6\uff1a{{value}}\uff0c\u8bf7\u53ca\u65f6\u5145\u503c"
		values = []interface{}{prompt, remaining}
	case dto.NotifyTypeGotify:
		content = "{{value}}\uff0c\u5f53\u524d\u5269\u4f59\u989d\u5ea6\u4e3a {{value}}\uff0c\u8bf7\u53ca\u65f6\u5145\u503c\u3002"
		values = []interface{}{prompt, remaining}
	}
	data := dto.NewNotify(dto.NotifyTypeQuotaExceed, prompt, content, values)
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
			data.Values[1] = logger.FormatQuota(int(current.Remaining))
			return true, nil
		},
	}
	err = notifyUser(relayInfo.UserId, relayInfo.UserEmail, relayInfo.UserSetting, data, delivery)
	if record != nil {
		// Never release after entering the transport, including errors or a failed
		// outcome update: SMTP may already have accepted the message.
		err = errors.Join(err, model.FinishQuotaNotification(record.Id, record.AttemptId, err == nil))
	}
	return err
}
