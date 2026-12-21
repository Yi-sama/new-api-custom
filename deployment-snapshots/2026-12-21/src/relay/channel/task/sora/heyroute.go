package sora

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/yisama/video"
	"github.com/gin-gonic/gin"
)

const heyRouteBillingKey = "heyroute_video_billing"

type heyRouteBilling struct {
	Seconds    int
	Resolution string
	UnitPrice  float64
}

func (a *TaskAdaptor) isHeyRoute() bool {
	return video.IsHeyRoute(a.baseURL)
}

func (a *TaskAdaptor) validateHeyRouteRequest(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	fail := func(err error) *dto.TaskError {
		return service.TaskErrorWrapperLocal(err, "invalid_video_request", http.StatusBadRequest)
	}
	if info.Action == constant.TaskActionRemix {
		return fail(fmt.Errorf("HeyRoute does not support the Sora remix endpoint"))
	}
	fields := make(map[string]any)
	switch {
	case strings.HasPrefix(c.GetHeader("Content-Type"), "application/json"):
		if err := common.UnmarshalBodyReusable(c, &fields); err != nil {
			return fail(err)
		}
	case strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data"):
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return fail(err)
		}
		for name, values := range form.Value {
			if len(values) != 1 {
				return fail(fmt.Errorf("duplicate video field: %s", name))
			}
			fields[name] = values[0]
		}
	default:
		return fail(fmt.Errorf("video requests require JSON or multipart/form-data"))
	}
	selection, err := video.NormalizeHeyRoute(fields, relaycommon.MaxTaskDurationSeconds)
	if err != nil {
		return fail(err)
	}

	basePrice, baseConfigured := ratio_setting.GetRawModelPrice(selection.Name, false)
	price := basePrice
	configured := baseConfigured
	if selection.PriceKey != selection.Name {
		price, configured = ratio_setting.GetRawModelPrice(selection.PriceKey, false)
	}
	if !baseConfigured || basePrice <= 0 || math.IsInf(basePrice, 0) || math.IsNaN(basePrice) ||
		!configured || price <= 0 || math.IsInf(price, 0) || math.IsNaN(price) {
		return fail(fmt.Errorf("HeyRoute video price is not configured for %s at %s", selection.Name, selection.Resolution))
	}
	c.Set(heyRouteBillingKey, heyRouteBilling{Seconds: selection.Seconds, Resolution: selection.Resolution, UnitPrice: common.RoundUnitPriceFloat(price, "second")})
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model: selection.Name, Prompt: selection.Prompt, Seconds: strconv.Itoa(selection.Seconds),
	})
	info.Action = constant.TaskActionTextToVideo
	return nil
}
