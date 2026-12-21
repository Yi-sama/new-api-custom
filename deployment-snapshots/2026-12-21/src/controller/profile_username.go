package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func validateProfileUsername(c *gin.Context, username string) bool {
	if !smsUsernameFormat.MatchString(username) {
		smsAuthError(c, http.StatusBadRequest, "Username must be 3 to 20 letters, digits or underscores and start with a letter")
		return false
	}
	var count int64
	if err := model.DB.Unscoped().Model(&model.User{}).
		Where("username = ? AND id <> ?", username, c.GetInt("id")).Count(&count).Error; err != nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Could not check username availability")
		return false
	}
	if count > 0 {
		smsAuthError(c, http.StatusConflict, "Username is already taken")
		return false
	}
	return true
}
