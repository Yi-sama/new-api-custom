package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/yisama/studio"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	GwayVideoChannelID       = 59
	GwayOwnerVideoChannelID  = 91
	GwayVideoQuoteContextKey = "gway_video_price_quote"
	gwayPricingURL           = "https://cf.6606.ai/api/pricing"
	gwayMaxCatalogBytes      = 1 << 20
	GwayMaxReferenceFiles    = 20
	GwayMaxReferenceFileSize = 32 << 20
)

var (
	gwayPricePattern   = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,10})?$`)
	gwayDurationRange  = regexp.MustCompile(`^([0-9]+)\s*[~-]\s*([0-9]+)$`)
	gwayPriceSyncOn    atomic.Bool
	gwayCurrentCatalog atomic.Pointer[gwayVideoCatalog]
)

type GwayVideoProfile struct {
	Currency        string             `json:"currency"`
	BillingUnit     string             `json:"billing_unit"`
	Durations       []int              `json:"durations"`
	Resolutions     []string           `json:"resolutions"`
	AspectRatios    []string           `json:"aspect_ratios,omitempty"`
	Modes           []string           `json:"modes,omitempty"`
	RequireDuration bool               `json:"require_duration"`
	Reference       GwayVideoReference `json:"-"`
}

type GwayVideoReference = studio.VideoReference

type GwayVideoQuote struct {
	Model     string
	UnitPrice decimal.Decimal
	Quantity  int
}

type gwayResolutionRate struct {
	standard  decimal.Decimal
	reference decimal.Decimal
}

type GwayVideoRates struct {
	profile            GwayVideoProfile
	prices             map[string]gwayResolutionRate
	hasReferencePrices bool
}

type gwayVideoCatalog struct {
	version string
	models  map[string]*GwayVideoRates
}

func GwayVideoPriceSyncEnabled() bool {
	return gwayPriceSyncOn.Load()
}

func IsGwayVideoPriceChannel(channel *Channel) bool {
	return channel != nil && channel.Status == common.ChannelStatusEnabled &&
		IsGwayVideoPriceRoute(channel.Id, channel.Type, channel.GetBaseURL())
}

func IsGwayVideoPriceRoute(id, channelType int, baseURL string) bool {
	if !gwayPriceSyncOn.Load() ||
		(id != GwayVideoChannelID && id != GwayOwnerVideoChannelID) ||
		channelType != constant.ChannelTypeOpenAI {
		return false
	}
	u, err := url.Parse(baseURL)
	return err == nil && u.Scheme == "https" && u.User == nil &&
		(u.Hostname() == "www.gway.dev" || u.Hostname() == "gway.dev" ||
			u.Hostname() == "6606.ai" || u.Hostname() == "www.6606.ai" ||
			u.Hostname() == "api.6606.ai" || u.Hostname() == "cf.6606.ai" ||
			u.Hostname() == "chuangwujie.com" || u.Hostname() == "www.chuangwujie.com")
}

func GwayVideoRatesFor(name string) *GwayVideoRates {
	if gwayPriceSyncOn.Load() {
		if catalog := gwayCurrentCatalog.Load(); catalog != nil {
			return catalog.models[name]
		}
	}
	return nil
}

// Do not widen an existing model's enabled durations or resolutions.
func (r *GwayVideoRates) Profile(local GwayVideoProfile) GwayVideoProfile {
	p := r.profile
	if len(local.Durations) > 0 {
		p.Durations = nil
		for _, duration := range local.Durations {
			if slices.Contains(r.profile.Durations, duration) {
				p.Durations = append(p.Durations, duration)
			}
		}
	}
	if len(local.Resolutions) > 0 {
		p.Resolutions = nil
		for _, resolution := range local.Resolutions {
			if slices.Contains(r.profile.Resolutions, resolution) {
				p.Resolutions = append(p.Resolutions, resolution)
			}
		}
	}
	if len(local.AspectRatios) > 0 {
		p.AspectRatios = nil
		for _, ratio := range local.AspectRatios {
			if ratio == "adaptive" && slices.Contains(local.Modes, "frames") {
				p.Reference.FrameRatio = ratio
			} else if slices.Contains(r.profile.AspectRatios, ratio) {
				p.AspectRatios = append(p.AspectRatios, ratio)
			}
		}
	}
	if len(local.Modes) > 0 {
		p.Modes = nil
		for _, mode := range r.profile.Modes {
			if slices.Contains(local.Modes, mode) {
				p.Modes = append(p.Modes, mode)
			}
		}
	}
	if !slices.Contains(p.Modes, "frames") {
		p.Reference.FrameRatio = ""
	}
	p.RequireDuration = local.RequireDuration
	return p
}

func (r *GwayVideoRates) Quote(model, resolution string, seconds int, reference bool) (GwayVideoQuote, bool) {
	tier := r.prices[resolution]
	rate := tier.standard
	if reference && r.hasReferencePrices {
		rate = tier.reference
	}
	if !rate.IsPositive() || !slices.Contains(r.profile.Durations, seconds) || !slices.Contains(r.profile.Resolutions, resolution) {
		return GwayVideoQuote{}, false
	}
	quantity := 1
	if r.profile.BillingUnit == "second" {
		quantity = seconds
	}
	return GwayVideoQuote{Model: model, UnitPrice: rate, Quantity: quantity}, true
}

type gwayUpstreamPriceTier struct {
	Key            string          `json:"key"`
	Resolution     string          `json:"resolution"`
	HasVideo       bool            `json:"has_video"`
	ReferenceVideo bool            `json:"reference_video"`
	Price          json.RawMessage `json:"price"`
	PricePerSecond json.RawMessage `json:"price_per_second"`
	PricePerItem   json.RawMessage `json:"price_per_item"`
}

type gwayUpstreamPrice struct {
	BillingMode string `json:"billing_mode"`
	Mode        string `json:"mode"`
	Rows        []struct {
		Resolution string          `json:"resolution"`
		Price      json.RawMessage `json:"price"`
		VideoPrice json.RawMessage `json:"video_price"`
	} `json:"rows"`
	Enabled           bool                    `json:"enabled"`
	Unit              string                  `json:"unit"`
	FinalPrice        bool                    `json:"final_price"`
	DefaultResolution string                  `json:"default_resolution"`
	Tiers             []gwayUpstreamPriceTier `json:"tiers"`
	ByGroup           map[string]struct {
		Tiers []gwayUpstreamPriceTier `json:"tiers"`
	} `json:"by_group"`
}

func (p gwayUpstreamPrice) rates(tiers []gwayUpstreamPriceTier) (map[string]gwayResolutionRate, error) {
	if len(tiers) == 0 {
		return nil, fmt.Errorf("empty video tariffs")
	}
	result := make(map[string]gwayResolutionRate)
	for _, tier := range tiers {
		resolution, amount, reference := tier.Resolution, tier.Price, tier.ReferenceVideo
		if tier.Key != "" {
			resolution, amount, reference = tier.Key, tier.PricePerItem, tier.HasVideo
			if p.Unit == "per_second" {
				amount = tier.PricePerSecond
			}
		}
		resolution = strings.ToLower(strings.TrimSpace(resolution))
		priceText := strings.Trim(string(amount), `"`)
		if resolution == "" || !gwayPricePattern.MatchString(priceText) {
			return nil, fmt.Errorf("invalid video price tier")
		}
		price, err := decimal.NewFromString(priceText)
		if err != nil || !price.IsPositive() {
			return nil, fmt.Errorf("invalid video price")
		}
		rate := result[resolution]
		slot := &rate.standard
		if reference {
			slot = &rate.reference
		}
		unit := "request"
		if p.Unit == "per_second" {
			unit = "second"
		}
		sale := VideoSaleUnitPrice(price, unit)
		if slot.IsPositive() && !slot.Equal(sale) {
			return nil, fmt.Errorf("conflicting video prices at %s", resolution)
		}
		*slot = sale
		result[resolution] = rate
	}
	return result, nil
}

func parseGwayVideoCatalog(body []byte) (*gwayVideoCatalog, error) {
	var payload struct {
		Success    bool               `json:"success"`
		Version    string             `json:"pricing_version"`
		GroupRatio map[string]float64 `json:"group_ratio"`
		Data       []struct {
			Name        string             `json:"model_name"`
			Endpoints   []string           `json:"supported_endpoint_types"`
			Billing     gwayUpstreamPrice  `json:"video_billing"`
			Pricing     gwayUpstreamPrice  `json:"video_pricing"`
			Parameters  string             `json:"api_parameters"`
			MemberRatio map[string]float64 `json:"member_group_ratio"`
		} `json:"data"`
	}
	if err := common.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid Gway catalog JSON: %w", err)
	}
	vipRatio, hasVIP := payload.GroupRatio["vip"]
	if !payload.Success || payload.GroupRatio["default"] != 1 || (hasVIP && vipRatio != 1) {
		return nil, fmt.Errorf("Gway price feed is unsuccessful or group pricing changed")
	}
	result := &gwayVideoCatalog{version: payload.Version, models: make(map[string]*GwayVideoRates)}
	for _, row := range payload.Data {
		if !slices.Contains(row.Endpoints, "openai-video") {
			continue
		}
		if row.Name == "" || len(row.Name) > 255 || strings.ContainsAny(row.Name, "\r\n\t,") || result.models[row.Name] != nil {
			return nil, fmt.Errorf("invalid or duplicate Gway model name")
		}
		p := row.Billing
		if len(row.Pricing.Rows) > 0 {
			p = row.Pricing
			if payload.GroupRatio["\u89c6\u9891"] != 1 || row.MemberRatio["\u89c6\u9891"] != 1 {
				return nil, fmt.Errorf("%s: video group tariff changed", row.Name)
			}
			if p.Mode != "resolution" && p.Mode != "resolution_video" {
				return nil, fmt.Errorf("%s: unsupported video price mode", row.Name)
			}
			switch p.BillingMode {
			case "per_second":
				p.Unit = "per_second"
			case "per_call":
				p.Unit = "per_request"
			default:
				return nil, fmt.Errorf("%s: unsupported video billing mode", row.Name)
			}
			p.Enabled = true
			for _, tier := range p.Rows {
				p.Tiers = append(p.Tiers, gwayUpstreamPriceTier{Resolution: tier.Resolution, Price: tier.Price})
				if p.Mode == "resolution_video" {
					p.Tiers = append(p.Tiers, gwayUpstreamPriceTier{
						Resolution: tier.Resolution, Price: tier.VideoPrice, ReferenceVideo: true,
					})
				}
			}
			// The new feed omits parameter documentation; unknown models stay unavailable.
			if row.Parameters == "" {
				continue
			}
		} else if row.Pricing.Enabled {
			p = row.Pricing
			if !p.FinalPrice {
				return nil, fmt.Errorf("%s: expected final upstream prices", row.Name)
			}
			p.Tiers = p.ByGroup["*"].Tiers
		}
		// New models without a published tariff remain unavailable.
		if !p.Enabled {
			continue
		}
		rates, err := p.rates(p.Tiers)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", row.Name, err)
		}
		for _, group := range []string{"default", "vip"} {
			if grouped, exists := p.ByGroup[group]; exists {
				other, err := p.rates(grouped.Tiers)
				if err != nil || !reflect.DeepEqual(rates, other) {
					return nil, fmt.Errorf("%s: inconsistent Gway group tariffs", row.Name)
				}
			}
		}
		profile, err := parseGwayVideoProfile(row.Parameters, p, rates)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", row.Name, err)
		}
		entry := &GwayVideoRates{profile: profile, prices: rates}
		for _, rate := range rates {
			entry.hasReferencePrices = entry.hasReferencePrices || rate.reference.IsPositive()
		}
		result.models[row.Name] = entry
	}
	if len(result.models) == 0 {
		return nil, fmt.Errorf("Gway feed returned no priced video models")
	}
	return result, nil
}

func parseGwayVideoProfile(raw string, tariff gwayUpstreamPrice, rates map[string]gwayResolutionRate) (GwayVideoProfile, error) {
	var parameters []struct {
		Name    string          `json:"name"`
		Range   string          `json:"range"`
		Default json.RawMessage `json:"default"`
	}
	if err := common.UnmarshalJsonStr(raw, &parameters); err != nil {
		return GwayVideoProfile{}, fmt.Errorf("invalid upstream video parameters")
	}
	p := GwayVideoProfile{Currency: "USD", BillingUnit: "request",
		Reference: GwayVideoReference{Protocol: "gway", MaxFiles: GwayMaxReferenceFiles, MaxFileBytes: GwayMaxReferenceFileSize}}
	switch tariff.Unit {
	case "per_second":
		p.BillingUnit = "second"
	case "per_request", "per_item":
	default:
		return p, fmt.Errorf("unsupported video billing unit")
	}
	for _, parameter := range parameters {
		values := strings.FieldsFunc(parameter.Range, func(r rune) bool { return r == ',' || r == ' ' })
		switch parameter.Name {
		case "duration", "seconds":
			bounds := gwayDurationRange.FindStringSubmatch(strings.TrimSpace(parameter.Range))
			if len(bounds) != 3 {
				return p, fmt.Errorf("missing bounded duration range")
			}
			low, firstErr := strconv.Atoi(bounds[1])
			high, lastErr := strconv.Atoi(bounds[2])
			first, err := strconv.Atoi(strings.Trim(string(parameter.Default), `"`))
			if firstErr != nil || lastErr != nil || err != nil || low < 1 || high > 30 || low > first || first > high {
				return p, fmt.Errorf("invalid upstream video duration range")
			}
			p.Durations = []int{first}
			for i := low; i <= high; i++ {
				if i != first {
					p.Durations = append(p.Durations, i)
				}
			}
		case "ratio":
			p.AspectRatios = values
		case "resolution":
			first := strings.ToLower(strings.Trim(string(parameter.Default), `"`))
			if tariff.DefaultResolution != "" {
				first = strings.ToLower(tariff.DefaultResolution)
			}
			if rates[first].standard.IsPositive() && slices.Contains(values, first) {
				p.Resolutions = append(p.Resolutions, first)
			}
			for _, value := range values {
				value = strings.ToLower(value)
				if rates[value].standard.IsPositive() && !slices.Contains(p.Resolutions, value) {
					p.Resolutions = append(p.Resolutions, value)
				}
			}
		case "images", "videos", "audios":
			bounds := gwayDurationRange.FindStringSubmatch(strings.TrimSpace(parameter.Range))
			if len(bounds) != 3 {
				continue
			}
			limit, err := strconv.Atoi(bounds[2])
			if err != nil {
				continue
			}
			limit = min(limit, GwayMaxReferenceFiles)
			switch parameter.Name {
			case "images":
				p.Reference.Images = limit
			case "videos":
				p.Reference.Videos = limit
			case "audios":
				p.Reference.Audios = limit
			}
		}
	}
	if p.Reference.Images+p.Reference.Videos+p.Reference.Audios > 0 {
		p.Modes = append(p.Modes, "reference")
	}
	if p.Reference.Images >= 2 {
		p.Modes = append(p.Modes, "frames")
	}
	p.Modes = append(p.Modes, "text")
	if len(p.Durations) == 0 || len(p.Resolutions) == 0 {
		return p, fmt.Errorf("no documented duration and priced resolution")
	}
	return p, nil
}

// The persisted, validated seed opts this deployment into live pricing.
func StartGwayVideoPriceSync(path string) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	gwayPriceSyncOn.Store(true)
	if err == nil {
		var catalog *gwayVideoCatalog
		catalog, err = parseGwayVideoCatalog(data)
		if err == nil {
			gwayCurrentCatalog.Store(catalog)
			common.SysLog(fmt.Sprintf("Gway video prices loaded: %d models; second +15%%, request +30%%", len(catalog.models)))
		}
	}
	if err != nil {
		common.SysError("Gway video price seed unavailable: " + err.Error())
	}
	go func() {
		client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		refresh := func() error {
			return refreshGwayVideoPrices(client, gwayPricingURL, path)
		}
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			if err := syncGwayVideoPrices(GetChannelById, refresh); err != nil {
				common.SysError("Gway video price sync failed; keeping last validated prices: " + err.Error())
			}
			<-ticker.C
		}
	}()
}

// Recheck routes each tick without clearing the validated catalog while paused.
func syncGwayVideoPrices(getChannel func(int, bool) (*Channel, error), refresh func() error) error {
	for _, id := range []int{GwayVideoChannelID, GwayOwnerVideoChannelID} {
		channel, err := getChannel(id, false)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read Gway video channel %d: %w", id, err)
		}
		if !IsGwayVideoPriceChannel(channel) {
			continue
		}
		for _, model := range channel.GetModels() {
			if strings.TrimSpace(model) != "" {
				return refresh()
			}
		}
	}
	return nil
}

func refreshGwayVideoPrices(client *http.Client, url, path string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if err := applyGwayPricingAuth(req, path); err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("upstream HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, gwayMaxCatalogBytes+1))
	if err != nil || len(data) > gwayMaxCatalogBytes {
		return fmt.Errorf("invalid Gway catalog response size or read")
	}
	seed, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("Gway documented parameter seed unavailable")
	}
	data, err = inheritGwayVideoParameters(data, seed)
	if err != nil {
		return err
	}
	catalog, err := parseGwayVideoCatalog(data)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(gwayCurrentCatalog.Load(), catalog) {
		file, err := os.CreateTemp(filepath.Dir(path), ".gway-price-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		if _, err := file.Write(data); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		if err := os.Rename(file.Name(), path); err != nil {
			return err
		}
		gwayCurrentCatalog.Store(catalog)
		InvalidatePricingCache()
	}
	common.SysLog(fmt.Sprintf("Gway video prices synced: %d models; second +15%%, request +30%%", len(catalog.models)))
	return nil
}

func applyGwayPricingAuth(req *http.Request, seedPath string) error {
	// Never send the account credential to a redirected or alternate origin.
	if req.URL.String() != gwayPricingURL {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(seedPath), "gway-pricing-auth.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Gway pricing credential file unreadable")
	}
	var auth struct {
		Token  string `json:"token"`
		UserID int    `json:"user_id"`
	}
	if common.Unmarshal(data, &auth) != nil || auth.UserID <= 0 ||
		strings.TrimSpace(auth.Token) == "" || strings.ContainsAny(auth.Token, "\r\n") {
		return fmt.Errorf("invalid Gway pricing credential configuration")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(auth.Token))
	req.Header.Set("New-Api-User", strconv.Itoa(auth.UserID))
	return nil
}

// Keep documented parameter bounds when the new authenticated feed only publishes tariffs.
func inheritGwayVideoParameters(body, seed []byte) ([]byte, error) {
	var saved struct {
		Data []struct {
			Name       string `json:"model_name"`
			Parameters string `json:"api_parameters"`
		} `json:"data"`
	}
	var envelope map[string]json.RawMessage
	if common.Unmarshal(seed, &saved) != nil || common.Unmarshal(body, &envelope) != nil {
		return nil, fmt.Errorf("invalid Gway parameter seed or feed")
	}
	var rows []map[string]json.RawMessage
	if common.Unmarshal(envelope["data"], &rows) != nil {
		return nil, fmt.Errorf("invalid Gway model rows")
	}
	parameters := make(map[string]string, len(saved.Data))
	for _, row := range saved.Data {
		parameters[row.Name] = row.Parameters
	}
	for _, row := range rows {
		var name, documented string
		var price gwayUpstreamPrice
		if common.Unmarshal(row["model_name"], &name) != nil {
			return nil, fmt.Errorf("invalid Gway model name")
		}
		if raw := row["api_parameters"]; len(raw) > 0 && common.Unmarshal(raw, &documented) != nil {
			return nil, fmt.Errorf("invalid Gway documented parameters")
		}
		if raw := row["video_pricing"]; len(raw) > 0 && common.Unmarshal(raw, &price) != nil {
			return nil, fmt.Errorf("invalid Gway published video prices")
		}
		if documented == "" && len(price.Rows) > 0 && parameters[name] != "" {
			value, err := common.Marshal(parameters[name])
			if err != nil {
				return nil, err
			}
			row["api_parameters"] = value
		}
	}
	data, err := common.Marshal(rows)
	if err != nil {
		return nil, err
	}
	envelope["data"] = data
	return common.Marshal(envelope)
}
