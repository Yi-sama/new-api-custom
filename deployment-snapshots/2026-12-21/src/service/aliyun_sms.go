package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

var (
	mainlandSMSNumber = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	aliyunSMSCode     = regexp.MustCompile(`^[0-9]{6}$`)
	aliyunResultCode  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)
)

type AliyunSMS struct {
	keyID, secret, signName, templateCode string
	httpClient                            *http.Client
}

func NewAliyunSMS(keyID, secret, signName, templateCode string) (*AliyunSMS, error) {
	if keyID == "" || secret == "" || signName == "" || templateCode == "" {
		return nil, errors.New("incomplete Aliyun SMS configuration")
	}
	return &AliyunSMS{
		keyID: keyID, secret: secret, signName: signName, templateCode: templateCode,
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// outID is the server-generated challenge ID, not an ID supplied by the login form.
func (s *AliyunSMS) Send(ctx context.Context, phone, outID string) error {
	if !mainlandSMSNumber.MatchString(phone) || outID == "" {
		return errors.New("invalid SMS challenge")
	}
	_, err := s.call(ctx, "SendSmsVerifyCode", url.Values{
		"PhoneNumber":      {phone},
		"OutId":            {outID},
		"SignName":         {s.signName},
		"TemplateCode":     {s.templateCode},
		"TemplateParam":    {`{"code":"##code##","min":"5"}`},
		"CodeLength":       {"6"},
		"ValidTime":        {"300"},
		"DuplicatePolicy":  {"1"},
		"Interval":         {"60"},
		"CodeType":         {"1"},
		"ReturnVerifyCode": {"false"},
	})
	return err
}

func (s *AliyunSMS) Verify(ctx context.Context, phone, outID, code string) (bool, error) {
	if !mainlandSMSNumber.MatchString(phone) || outID == "" || !aliyunSMSCode.MatchString(code) {
		return false, errors.New("invalid SMS challenge or code format")
	}
	response, err := s.call(ctx, "CheckSmsVerifyCode", url.Values{
		"PhoneNumber": {phone},
		"OutId":       {outID},
		"VerifyCode":  {code},
	})
	if err != nil {
		return false, err
	}
	return response.Model.VerifyResult == "PASS" && response.Model.OutID == outID, nil
}

type aliyunSMSResponse struct {
	Code    string
	Success bool
	Model   struct {
		VerifyResult string
		OutID        string `json:"OutId"`
	}
}

func (s *AliyunSMS) call(ctx context.Context, action string, params url.Values) (aliyunSMSResponse, error) {
	var result aliyunSMSResponse
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return result, err
	}
	params.Set("Action", action)
	params.Set("Version", "2017-05-25")
	params.Set("Format", "JSON")
	params.Set("CountryCode", "86")
	params.Set("AccessKeyId", s.keyID)
	params.Set("SignatureMethod", "HMAC-SHA1")
	params.Set("SignatureVersion", "1.0")
	params.Set("SignatureNonce", hex.EncodeToString(nonce))
	params.Set("Timestamp", time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	canonical := strings.ReplaceAll(params.Encode(), "+", "%20")
	escaped := strings.ReplaceAll(url.QueryEscape(canonical), "+", "%20")
	mac := hmac.New(sha1.New, []byte(s.secret+"&"))
	_, _ = mac.Write([]byte("POST&%2F&" + escaped))
	params.Set("Signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://dypnsapi.aliyuncs.com/", strings.NewReader(params.Encode()))
	if err != nil {
		return result, errors.New("could not prepare Aliyun SMS request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return result, errors.New("Aliyun SMS request did not complete")
	}
	defer resp.Body.Close()
	if err := common.DecodeJson(io.LimitReader(resp.Body, 32<<10), &result); err != nil {
		return result, fmt.Errorf("invalid Aliyun SMS response (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK || !result.Success || result.Code != "OK" {
		if !aliyunResultCode.MatchString(result.Code) {
			result.Code = "UNKNOWN"
		}
		return result, fmt.Errorf("Aliyun SMS request rejected (HTTP %d, %s)", resp.StatusCode, result.Code)
	}
	return result, nil
}
