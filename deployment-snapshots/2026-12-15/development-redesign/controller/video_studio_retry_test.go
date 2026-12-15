package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
)

// 重投必须同时满足：确认已退款、结果确实无法判定、还没跑满 3 次。
func TestStudioRetryDecision(t *testing.T) {
	cases := []struct {
		name     string
		retries  int
		refunded bool
		unknown  bool
		want     bool
	}{
		{name: "首次无法判定且已退款", retries: 0, refunded: true, unknown: true, want: true},
		{name: "第二次无法判定且已退款", retries: 1, refunded: true, unknown: true, want: true},
		{name: "第三次已跑满", retries: 2, refunded: true, unknown: true, want: false},
		{name: "已退款但次数超限", retries: 5, refunded: true, unknown: true, want: false},
		{name: "未退款不重投", retries: 0, refunded: false, unknown: true, want: false},
		{name: "未退款且已重投过", retries: 1, refunded: false, unknown: true, want: false},
		{name: "上游已给出答复不重投", retries: 0, refunded: true, unknown: false, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			job := &model.StudioJob{ID: "job-1", RetryCount: tc.retries}
			if got := studioRetryAllowed(job, tc.refunded, tc.unknown); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// 每次重投都要换成独立的计费标识，否则退款后重开会触发 request conflict。
func TestStudioAttemptRequestID(t *testing.T) {
	job := &model.StudioJob{ID: "0123456789abcdef"}
	if got := studioAttemptRequestID(job); got != "0123456789abcdef" {
		t.Fatalf("first attempt must keep the job id, got %q", got)
	}
	job.RetryCount = 1
	if got := studioAttemptRequestID(job); got != "0123456789abcdef-r2" {
		t.Fatalf("second attempt id = %q", got)
	}
	job.RetryCount = 2
	if got := studioAttemptRequestID(job); got != "0123456789abcdef-r3" {
		t.Fatalf("third attempt id = %q", got)
	}
	long := &model.StudioJob{ID: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", RetryCount: 2}
	if got := len(studioAttemptRequestID(long)); got > 64 {
		t.Fatalf("attempt request id is %d characters, over the 64 character column", got)
	}
}