package common

import (
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	app "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting"
	"github.com/tidwall/gjson"
)

const receiptSocket = "/data/.fast-check.sock"
const receiptTimeout = 950 * time.Millisecond

var receiptUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// Attempt-local only. A response header identifies a candidate but can never
// authorize a charge. The ledger lookup happens once, after successful delivery.
type fastReceipt struct {
	model, id, path string
	channel         int
	completed       bool
	rejected        bool
	checked         bool
	verified        bool
}

type receiptQuery struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Output  int    `json:"output"`
	Channel int    `json:"channel"`
	Path    string `json:"path"`
	Stream  bool   `json:"stream"`
}

func (info *RelayInfo) fastReceiptRoute() string {
	if !info.FastMode || !info.FastModeRequested || info.ChannelMeta == nil ||
		info.ChannelType != constant.ChannelTypeSub2API || !info.ChannelSetting.TrustSub2APIFastProtocol ||
		info.ChannelSetting.Proxy != "" || info.ChannelIsMultiKey || info.IsModelMapped ||
		info.OriginModelName != info.UpstreamModelName || info.fastReceipt.model != info.UpstreamModelName ||
		!setting.IsFastModeModel(info.OriginModelName) {
		return ""
	}
	switch info.RelayMode {
	case relayconstant.RelayModeResponses:
		return "/v1/responses"
	case relayconstant.RelayModeChatCompletions:
		return "/v1/chat/completions"
	}
	return ""
}

// Sub2API assigns its own random ID. Discard any caller or plugin-provided
// correlation or protocol header after all outgoing overrides have run.
func (info *RelayInfo) PrepareFastReceipt(req *http.Request) {
	// Reset even on a transport replay which does not rebuild the JSON body.
	info.fastReceipt = fastReceipt{model: info.fastReceipt.model}
	path := info.fastReceiptRoute()
	if path == "" || info.ChannelBaseUrl != "http://sub2api:8080" || (info.ChannelId != 32 && info.ChannelId != 34) ||
		req == nil || req.URL == nil || req.Method != http.MethodPost ||
		req.URL.User != nil || req.URL.Scheme+"://"+req.URL.Host != info.ChannelBaseUrl ||
		req.URL.EscapedPath() != path || (req.Host != "" && req.Host != req.URL.Host) {
		return
	}
	for k := range req.Header {
		if strings.EqualFold(k, "X-Client-Request-ID") || strings.EqualFold(k, "X-Sub2API-Fast-Protocol") ||
			strings.EqualFold(k, "X-Request-ID") || strings.EqualFold(k, app.RequestIdKey) {
			delete(req.Header, k)
		}
	}
	info.fastReceipt.path = path
	info.fastReceipt.channel = info.ChannelId
}

func (info *RelayInfo) CaptureFastReceipt(resp *http.Response) {
	r := &info.fastReceipt
	r.id = ""
	if r.path == "" || resp == nil || resp.StatusCode != http.StatusOK || resp.Request == nil ||
		resp.Request.URL == nil || resp.Request.URL.EscapedPath() != r.path ||
		resp.Request.URL.Scheme+"://"+resp.Request.URL.Host != info.ChannelBaseUrl {
		return
	}
	ids := resp.Header.Values("X-Client-Request-ID")
	if len(ids) == 1 && receiptUUID.MatchString(ids[0]) {
		r.id = ids[0]
	}
}

func (info *RelayInfo) observeReceiptOutcome(data []byte, event string) {
	r := &info.fastReceipt
	if !gjson.ValidBytes(data) {
		r.rejected = true
		return
	}
	// Sub2API Chat streams report "auto" on the role/text deltas, before
	// the finish and usage chunks declare the effective response tier.
	// Do not treat this preview as either authorization or a downgrade.
	if info.IsStream && r.path == "/v1/chat/completions" && info.FastModeTier == "auto" && !r.completed {
		choices := gjson.GetBytes(data, "choices")
		preview := choices.IsArray() && len(choices.Array()) > 0 &&
			gjson.GetBytes(data, "error").Type == gjson.Null &&
			gjson.GetBytes(data, "usage").Type == gjson.Null &&
			gjson.GetBytes(data, "model").String() == r.model
		choices.ForEach(func(_, choice gjson.Result) bool {
			preview = preview && choice.Get("finish_reason").Type == gjson.Null && choice.Get("delta").IsObject()
			return preview
		})
		if preview {
			return
		}
	}
	if info.FastModeTier != "default" {
		r.rejected = true
		return
	}
	prefix := ""
	if r.path == "/v1/responses" && info.IsStream {
		if event != "response.completed" && event != "response.done" {
			r.rejected = true
			return
		}
		prefix = "response."
	}
	if gjson.GetBytes(data, prefix+"error").Type != gjson.Null {
		r.rejected = true
		return
	}
	if r.path == "/v1/responses" {
		if gjson.GetBytes(data, prefix+"status").String() != "completed" ||
			gjson.GetBytes(data, prefix+"model").String() != r.model ||
			gjson.GetBytes(data, prefix+"service_tier").String() != "default" {
			r.rejected = true
			return
		}
	} else {
		declared := gjson.GetBytes(data, "model").String()
		if declared != "" && declared != r.model {
			r.rejected = true
			return
		}
		if !info.IsStream {
			reason := gjson.GetBytes(data, "choices.0.finish_reason").String()
			if reason == "" || reason == "content_filter" || declared == "" {
				r.rejected = true
				return
			}
		}
	}
	r.completed = true
}

func (info *RelayInfo) VerifiedOAuthFast() bool {
	return info.fastReceipt.verified && info.FastModeTier == "default" && info.FastModeRequested && info.FastMode
}

func (info *RelayInfo) ResolveFastReceipt(output int) {
	info.resolveFastReceipt(output, receiptSocket)
}

func (info *RelayInfo) resolveFastReceipt(output int, socket string) {
	r := &info.fastReceipt
	if r.checked || r.id == "" || info.FastModeTier != "default" || r.rejected || !r.completed ||
		output <= 0 || info.PerformanceBusinessRejection || r.path != info.fastReceiptRoute() ||
		r.channel != info.ChannelId || info.ResponseModel.Mismatch() {
		return
	}
	if info.IsStream {
		outcome := info.StreamStatus.OutcomeSnapshot()
		if outcome.HasErrors || outcome.Response != ResponseOutcomeCompleted ||
			(outcome.EndReason != StreamEndReasonDone && outcome.EndReason != StreamEndReasonEOF) {
			return
		}
	}
	r.checked = true
	// A dedicated local endpoint, never a URL or socket from the request.
	// Only the binding for this station may answer. No prompts or secrets.
	if info.ChannelBaseUrl != "http://sub2api:8080" || (r.channel != 32 && r.channel != 34) {
		return
	}
	query := receiptQuery{ID: r.id, Model: r.model, Channel: r.channel, Output: output, Path: r.path, Stream: info.IsStream}
	if !checkFastReceipt(query, socket) {
		return
	}
	r.verified = true
	info.FastModeProtocol = "sub2api-oauth-ledger-v1"
	info.PriceData.AddOtherRatio("fast_mode", info.FastModeBillingRatio())
}

func checkFastReceipt(query receiptQuery, socket string) bool {
	payload, err := app.Marshal(query)
	if err != nil {
		return false
	}
	deadline := time.Now().Add(receiptTimeout)
	conn, err := net.DialTimeout("unix", socket, 100*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	if conn.SetDeadline(deadline) != nil {
		return false
	}
	if n, err := conn.Write(append(payload, '\n')); err != nil || n != len(payload)+1 {
		return false
	}
	want := "verified " + query.ID + "\n"
	reply, err := io.ReadAll(io.LimitReader(conn, int64(len(want)+1)))
	return err == nil && string(reply) == want
}
