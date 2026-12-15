package controller

import (
	"errors"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

func beginIPRegistration(c *gin.Context) (*common.RegistrationIPReservation, error) {
	reservation, err := common.ReserveRegistrationIP(c.Request.Context(), c.ClientIP())
	if err == nil {
		return reservation, nil
	}
	status := http.StatusServiceUnavailable
	message := "Registration protection is temporarily unavailable."
	if errors.Is(err, common.ErrRegistrationIPLimit) {
		status = http.StatusTooManyRequests
		message = err.Error()
		c.Header("Retry-After", "86400")
	} else {
		common.SysError("registration protection failed: " + err.Error())
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "message": message})
	return nil, err
}
