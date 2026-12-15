package controller

import (
	"net/http"
	"os"
	"testing"
)

// 这些文案来自线上真实失败样本（logs.type = 5），改动前先看这里。
func TestStudioStationFailureMessageWording(t *testing.T) {
	cases := []struct {
		name   string
		status int
		detail string
		want   string
	}{
		{
			name:   "预扣费余额不足（原始文本）",
			status: http.StatusForbidden,
			detail: "预扣费额度失败, 用户剩余额度: ＄1.000000, 需要预扣费额度: ＄34.425000",
			want:   "余额不足，本次需要 ＄34.43，当前剩余 ＄1.00，请充值后重试。",
		},
		{
			name:   "预扣费余额不足（JSON）",
			status: http.StatusForbidden,
			detail: "预扣费额度失败, 用户剩余额度: ¥8.430000, 需要预扣费额度: ¥9.000000",
			want:   "余额不足，本次需要 ¥9.00，当前剩余 ¥8.43，请充值后重试。",
		},
		{
			name:   "余额不足但金额缺失",
			status: http.StatusForbidden,
			detail: `{"code":"insufficient_user_quota"}`,
			want:   "余额不足，请充值后重试。",
		},
		{
			name:   "模型已下架",
			status: http.StatusServiceUnavailable,
			detail: `{"error":{"code":"model_not_found","message":"No available channel for this model under the current group"}}`,
			want:   "该模型已经下架，暂时无法使用，请更换其他模型。",
		},
		{
			name:   "当前分组无可用渠道",
			status: http.StatusServiceUnavailable,
			detail: "No available channel for model in the current group",
			want:   "该模型当前不可用，请稍后再试或更换其他模型。",
		},
		{
			name:   "请求体格式无法解析",
			status: http.StatusBadRequest,
			detail: "请求体格式无法解析：请检查请求是否符合该模型的接口格式。",
			want:   "请求格式不符合该模型的接口要求，请重新填写参数后重试。",
		},
		{
			name:   "451 内容拦截",
			status: http.StatusUnavailableForLegalReasons,
			detail: "Unable to show the generated image. The image was filtered out because it violated Google's Generative AI Prohibited Use policy",
			want:   "状态码 451：内容被上游安全策略拦截（违反 Google 生成式 AI 禁止使用政策）。被拦截的结果不计费，请修改提示词后重试。",
		},
		{
			name:   "上游自己的报错不改写",
			status: http.StatusInternalServerError,
			detail: "image is required",
			want:   "",
		},
		{
			name:   "上游吞吐失败不改写",
			status: http.StatusBadGateway,
			detail: "Upstream request failed",
			want:   "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := studioStationFailureMessage(tc.status, tc.detail); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStudioMoneyAmountsRoundsToCents(t *testing.T) {
	got := studioMoneyAmounts("用户剩余额度: ＄1.000000, 需要预扣费额度: ＄34.425000")
	want := []string{"＄1.00", "＄34.43"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := studioMoneyAmounts("no money here"); len(got) != 0 {
		t.Fatalf("expected no amounts, got %v", got)
	}
}

func TestStudioSubmissionRejectionKeepsUpstreamText(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "response-")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(`{"error":{"message":"image is required"}}`); err != nil {
		t.Fatal(err)
	}
	message, station := studioSubmissionRejection(file, &studioResponseFile{status: http.StatusInternalServerError})
	if station {
		t.Fatal("an upstream failure must not be reported as a station failure")
	}
	want := "generation request was rejected (HTTP 500): image is required"
	if message != want {
		t.Fatalf("got %q, want %q", message, want)
	}
}