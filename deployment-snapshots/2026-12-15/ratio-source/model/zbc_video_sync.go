package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	zbcVideoOrigin               = "https://openzbc.top"
	zbcVideoEndpoint             = "openai-video"
	zbcVideoModelEndpointDetails = `{"openai-video":{"method":"POST","path":"/v1/videos"}}`
	ZBCAPIVideoQuoteContextKey   = "zbcapi_video_quoted"
)

var (
	zbcVideoID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	zbcResolution  = regexp.MustCompile(`(?i)(480p|720p|1080p|4k)`)
	zbcDuration    = regexp.MustCompile(`([0-9]{1,4})\s*[-\x{2013}\x{2014}~]\s*([0-9]{1,4})\s*\x{79d2}`)
	zbcFixedTariff = regexp.MustCompile(`^tier\("base",\s*u\("(seconds|video_count)"\)\s*\*\s*([0-9]{1,6}(?:\.[0-9]{1,8})?)\)$`)
)

type zbcVideoParameters struct {
	Provider  string           `json:"provider"`
	UnitPrice string           `json:"zbcapi_unit_price,omitempty"`
	Video     GwayVideoProfile `json:"video"`
}

type ZBCAPIVideoTariff struct {
	UnitPrice decimal.Decimal
	Unit      string
	Durations []int
}

func IsZBCAPIVideoRoute(id int, base string) bool {
	return id == ZBCAPIVideoChannelID && strings.TrimSuffix(base, "/") == zbcVideoOrigin
}

func zbcVideoChannel(channel *Channel) bool {
	return channel.Name == "ZBCAPI" && IsZBCAPIVideoRoute(channel.Id, channel.GetBaseURL()) &&
		channel.Type == constant.ChannelTypeOpenAI && slices.Contains(channel.GetGroups(), "video") &&
		channel.Status == common.ChannelStatusEnabled && !channel.ChannelInfo.IsMultiKey &&
		strings.TrimSpace(channel.Key) != "" && !strings.ContainsAny(channel.Key, "\r\n") &&
		(channel.ModelMapping == nil || strings.TrimSpace(*channel.ModelMapping) == "" ||
			strings.TrimSpace(*channel.ModelMapping) == "{}")
}

func zbcVideoTariff(meta *Model) (ZBCAPIVideoTariff, bool) {
	var p zbcVideoParameters
	if !meta.isZBCAPIVideo() || common.UnmarshalJsonStr(meta.Parameters, &p) != nil ||
		p.Provider != "zbcapi" || p.Video.Currency != "USD" || len(p.Video.Durations) == 0 ||
		(p.Video.BillingUnit != "second" && p.Video.BillingUnit != "request") ||
		!gwayPricePattern.MatchString(p.UnitPrice) {
		return ZBCAPIVideoTariff{}, false
	}
	rate, err := decimal.NewFromString(p.UnitPrice)
	if err != nil || !rate.IsPositive() {
		return ZBCAPIVideoTariff{}, false
	}
	for _, seconds := range p.Video.Durations {
		if seconds < 1 || seconds > constant.MaxTaskDurationSeconds {
			return ZBCAPIVideoTariff{}, false
		}
	}
	return ZBCAPIVideoTariff{
		UnitPrice: common.RoundUnitPrice(rate, p.Video.BillingUnit), Unit: p.Video.BillingUnit, Durations: p.Video.Durations,
	}, true
}

// Load routing and the tariff in the same database read. An offlined model
// cannot be submitted by a worker still holding a previous channel cache.
func ZBCAPIVideoTaskTariff(name string) (ZBCAPIVideoTariff, bool, error) {
	meta, err := zbcVideoTaskModel(name)
	if err != nil {
		return ZBCAPIVideoTariff{}, false, err
	}
	tariff, ok := zbcVideoTariff(meta)
	return tariff, ok, nil
}

func ZBCAPIVideoTaskDurations(name string) ([]int, error) {
	meta, err := zbcVideoTaskModel(name)
	if err != nil {
		return nil, err
	}
	var p zbcVideoParameters
	if !meta.isZBCAPIVideo() || common.UnmarshalJsonStr(meta.Parameters, &p) != nil ||
		p.Provider != "zbcapi" || len(p.Video.Durations) == 0 {
		return nil, errors.New("ZBCAPI video model duration profile is unavailable")
	}
	for _, seconds := range p.Video.Durations {
		if seconds < 1 || seconds > constant.MaxTaskDurationSeconds {
			return nil, errors.New("invalid ZBCAPI video model duration profile")
		}
	}
	return p.Video.Durations, nil
}

func zbcVideoTaskModel(name string) (*Model, error) {
	active := DB.Model(&Ability{}).Select("model").
		Where("channel_id = ? AND enabled = ?", ZBCAPIVideoChannelID, true)
	var meta Model
	if err := DB.Where("model_name = ? AND model_name IN (?) AND status = 1", name, active).Take(&meta).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("ZBCAPI video model is not enabled")
		}
		return nil, err
	}
	return &meta, nil
}

type zbcPricingRow struct {
	Name        string   `json:"model_name"`
	Description string   `json:"description"`
	Endpoints   []string `json:"supported_endpoint_types"`
	Groups      []string `json:"enable_groups"`
	Mode        string   `json:"billing_mode"`
	Expr        string   `json:"billing_expr"`
}

func zbcVideoSaleTariff(row zbcPricingRow) (ZBCAPIVideoTariff, bool) {
	match := zbcFixedTariff.FindStringSubmatch(strings.TrimSpace(row.Expr))
	if row.Mode != "tiered_expr" || len(match) == 0 || !slices.Contains(row.Groups, "default") {
		return ZBCAPIVideoTariff{}, false
	}
	rate, err := decimal.NewFromString(match[2])
	if err != nil || !rate.IsPositive() {
		return ZBCAPIVideoTariff{}, false
	}
	unit := "request"
	if match[1] == "seconds" {
		unit = "second"
	}
	sale := VideoSaleUnitPrice(rate, unit)
	if !gwayPricePattern.MatchString(sale.String()) {
		return ZBCAPIVideoTariff{}, false
	}
	return ZBCAPIVideoTariff{UnitPrice: sale, Unit: unit}, true
}

func zbcModelConfig(row zbcPricingRow) (Model, bool) {
	tariff, ok := zbcVideoSaleTariff(row)
	if !ok {
		return Model{}, false
	}
	resolution := strings.ToLower(zbcResolution.FindString(row.Name))
	if resolution == "" {
		matches := zbcResolution.FindAllString(row.Description, -1)
		if len(matches) != 1 {
			return Model{}, false
		}
		resolution = strings.ToLower(matches[0])
	}
	durations, ok := zbcVideoDurations(row.Description)
	if !ok {
		return Model{}, false
	}
	profile := GwayVideoProfile{
		Currency: "USD", BillingUnit: tariff.Unit, Resolutions: []string{resolution},
		AspectRatios: []string{"16:9", "9:16", "1:1"}, Modes: []string{"text", "reference"},
	}
	if tariff.Unit == "second" {
		profile.RequireDuration = true
	}
	for _, ratio := range []string{"4:3", "3:4", "21:9"} {
		if strings.Contains(row.Description, ratio) {
			profile.AspectRatios = append(profile.AspectRatios, ratio)
		}
	}
	profile.Durations = durations
	parameters, err := common.Marshal(zbcVideoParameters{
		Provider: "zbcapi", UnitPrice: tariff.UnitPrice.String(), Video: profile,
	})
	if err != nil {
		return Model{}, false
	}
	return Model{
		ModelName: row.Name, Description: row.Description, Endpoints: zbcVideoModelEndpointDetails,
		Parameters: string(parameters), Tags: "video,zbcapi", Status: 1,
	}, true
}

func zbcVideoDurations(description string) ([]int, bool) {
	duration := zbcDuration.FindStringSubmatch(description)
	if len(duration) != 3 {
		return nil, false
	}
	lo, _ := strconv.Atoi(duration[1])
	hi, _ := strconv.Atoi(duration[2])
	if lo < 1 || hi < lo || hi > constant.MaxTaskDurationSeconds {
		return nil, false
	}
	durations := make([]int, 0, hi-lo+1)
	for seconds := lo; seconds <= hi; seconds++ {
		durations = append(durations, seconds)
	}
	return durations, true
}

func zbcReadJSON(client *http.Client, origin, path, token string, dst any) error {
	req, err := http.NewRequest(http.MethodGet, origin+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", req.URL.Path, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, gwayMaxCatalogBytes+1))
	if err != nil || len(data) > gwayMaxCatalogBytes {
		return fmt.Errorf("could not read %s response", req.URL.Path)
	}
	if err := common.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("%s returned invalid JSON", req.URL.Path)
	}
	return nil
}

func fetchZBCVideoPrices(client *http.Client, origin string) (map[string]zbcPricingRow, error) {
	var catalog struct {
		Success   bool                           `json:"success"`
		Data      []zbcPricingRow                `json:"data"`
		Endpoints map[string]common.EndpointInfo `json:"supported_endpoint"`
		Ratios    map[string]float64             `json:"group_ratio"`
	}
	if err := zbcReadJSON(client, origin, "/api/pricing", "", &catalog); err != nil {
		return nil, err
	}
	endpoint := catalog.Endpoints[zbcVideoEndpoint]
	if !catalog.Success || endpoint.Path != "/v1/videos" || endpoint.Method != http.MethodPost || catalog.Ratios["default"] != 1 {
		return nil, errors.New("ZBCAPI video catalog unavailable or upstream group pricing changed")
	}
	prices := make(map[string]zbcPricingRow)
	for _, row := range catalog.Data {
		if !slices.Contains(row.Endpoints, zbcVideoEndpoint) {
			continue
		}
		if _, seen := prices[row.Name]; seen || !zbcVideoID.MatchString(row.Name) {
			return nil, errors.New("invalid ZBCAPI video model ID")
		}
		for _, group := range row.Groups {
			if catalog.Ratios[group] != 1 {
				return nil, errors.New("ZBCAPI upstream video group pricing changed")
			}
		}
		prices[row.Name] = row
	}
	if len(prices) == 0 {
		return nil, errors.New("empty ZBCAPI video catalog")
	}
	return prices, nil
}

// Route health owns availability; tariff/capability refreshes never rewrite routes.
func applyZBCVideoPrices(db *gorm.DB, previous *Channel, prices map[string]zbcPricingRow) (changed bool, active int, blocked []string, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		var channel Channel
		if err := lockForUpdate(tx).Take(&channel, previous.Id).Error; err != nil {
			return err
		}
		if !zbcVideoChannel(&channel) || channel.Key != previous.Key ||
			channel.Models != previous.Models || channel.Group != previous.Group {
			return errors.New("ZBCAPI channel changed while collecting upstream data")
		}
		current := channel.GetModels()
		var metadata []Model
		if len(current) != 0 {
			if err := lockForUpdate(tx).Where("model_name IN ?", current).Find(&metadata).Error; err != nil {
				return err
			}
		}
		metaMap := make(map[string]*Model)
		for i := range metadata {
			m := &metadata[i]
			if metaMap[m.ModelName] != nil {
				return fmt.Errorf("duplicate local model metadata for %s", m.ModelName)
			}
			metaMap[m.ModelName] = m
		}
		var conflicts []string
		if len(current) != 0 {
			if err := tx.Model(&Ability{}).Where("channel_id <> ? AND model IN ?", channel.Id, current).
				Distinct().Pluck("model", &conflicts).Error; err != nil {
				return err
			}
		}
		now := common.GetTimestamp()
		for _, name := range current {
			if slices.Contains(conflicts, name) {
				continue // The metadata name is global; do not change a shared route.
			}
			m := metaMap[name]
			if m == nil || !m.isZBCAPIVideo() || m.Status != 1 || m.NameRule != NameRuleExact {
				continue
			}
			tariff, ok := zbcVideoSaleTariff(prices[name])
			durations, durationOK := zbcVideoDurations(prices[name].Description)
			var profile zbcVideoParameters
			if !ok || !durationOK || common.UnmarshalJsonStr(m.Parameters, &profile) != nil ||
				profile.Provider != "zbcapi" || profile.Video.Currency != "USD" ||
				profile.Video.BillingUnit != tariff.Unit {
				blocked = append(blocked, name)
				continue
			}
			if profile.UnitPrice != tariff.UnitPrice.String() || !slices.Equal(profile.Video.Durations, durations) {
				var parameters map[string]json.RawMessage
				if err := common.UnmarshalJsonStr(m.Parameters, &parameters); err != nil {
					return err
				}
				value, err := common.Marshal(tariff.UnitPrice.String())
				if err != nil {
					return err
				}
				parameters["zbcapi_unit_price"] = value
				var video map[string]json.RawMessage
				if err := common.Unmarshal(parameters["video"], &video); err != nil {
					return err
				}
				value, err = common.Marshal(durations)
				if err != nil {
					return err
				}
				video["durations"] = value
				parameters["video"], err = common.Marshal(video)
				if err != nil {
					return err
				}
				body, err := common.Marshal(parameters)
				if err != nil {
					return err
				}
				if err := tx.Model(m).Updates(map[string]any{
					"parameters": string(body), "updated_time": now,
				}).Error; err != nil {
					return err
				}
				changed = true
			}
			active++
		}
		return nil
	})
	return changed, active, blocked, err
}

func StartZBCAPIVideoSync(enablePath string) {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		var next time.Time
		for {
			if info, err := os.Stat(enablePath); err == nil && info.Mode().IsRegular() {
				if !time.Now().Before(next) {
					syncZBCAPIVideo(client, enablePath)
					next = time.Now().Add(5 * time.Minute)
				}
			} else {
				next = time.Time{}
			}
			<-ticker.C
		}
	}()
}

func syncZBCAPIVideo(client *http.Client, enablePath string) {
	channel, err := GetChannelById(ZBCAPIVideoChannelID, true)
	if err != nil || !zbcVideoChannel(channel) {
		common.SysLog("ZBCAPI video sync paused: channel identity, status or configuration did not match")
		return
	}
	prices, err := fetchZBCVideoPrices(client, zbcVideoOrigin)
	if err != nil {
		common.SysError("ZBCAPI video sync kept last configuration: " + err.Error())
		return
	}
	if _, err := os.Stat(enablePath); err != nil {
		return
	}
	changed, active, blocked, err := applyZBCVideoPrices(DB, channel, prices)
	if err != nil {
		common.SysError("ZBCAPI video sync kept last configuration: " + err.Error())
		return
	}
	if changed {
		InvalidatePricingCache()
	}
	sort.Strings(blocked)
	common.SysLog(fmt.Sprintf("ZBCAPI video price sync complete: catalog=%d active=%d changed=%t unsupported_tariffs=%v; routes unchanged",
		len(prices), active, changed, blocked))
}
