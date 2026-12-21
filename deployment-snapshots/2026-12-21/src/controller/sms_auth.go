package controller

import (
	"errors"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const smsChallengePurpose = "sms_challenge"

var smsPhoneFormat = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
var smsCodeFormat = regexp.MustCompile(`^[0-9]{6}$`)
var smsUsernameFormat = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{2,19}$`)

type smsAuthRequest struct {
	Mode      string `json:"mode"`
	Phone     string `json:"phone"`
	Binding   string `json:"binding"`
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
	Invite    string `json:"invite"`
	Password  string `json:"password"`
	Username  string `json:"username"`
}

type smsChallenge struct {
	PhoneHash string
	OutID     string
}

func smsAuthEnabled() bool {
	return common.GetEnvOrDefaultBool("SMS_AUTH_ENABLED", false)
}

func smsProvider() (*service.AliyunSMS, error) {
	p := os.Getenv("ALIYUN_SMS_CREDENTIAL_FILE")
	if p == "" {
		return nil, errors.New("SMS provider credentials are not configured")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, errors.New("could not read SMS provider credentials")
	}
	var secret struct {
		AccessKeyID     string
		AccessKeySecret string
	}
	if common.Unmarshal(raw, &secret) != nil {
		return nil, errors.New("invalid SMS provider credentials")
	}
	return service.NewAliyunSMS(secret.AccessKeyID, secret.AccessKeySecret,
		os.Getenv("ALIYUN_SMS_SIGN_NAME"), os.Getenv("ALIYUN_SMS_TEMPLATE_CODE"))
}

func smsAuthError(c *gin.Context, code int, message string) {
	setAuthNoStore(c)
	c.JSON(code, gin.H{"success": false, "message": message})
}

func RequireLegacyEmailAuth(c *gin.Context) {
	if smsAuthEnabled() {
		smsAuthError(c, http.StatusForbidden, "Direct email authentication is disabled")
		c.Abort()
		return
	}
	c.Next()
}

func validatePasswordLogin(user *model.User) error {
	phone := strings.TrimPrefix(strings.TrimSpace(user.Username), "+86")
	if !smsAuthEnabled() || !smsPhoneFormat.MatchString(phone) {
		return user.ValidateAndFill()
	}
	var identity model.SMSIdentity
	if err := model.DB.First(&identity, "phone_hash = ?", smsIdentityHash(phone)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return user.ValidateAndFill()
		}
		return model.ErrDatabase
	}
	account, err := model.GetUserById(identity.UserID, true)
	if err != nil || account.Id != identity.UserID || account.Status != common.UserStatusEnabled ||
		account.Password == "" || !common.ValidatePasswordAndHash(user.Password, account.Password) {
		return model.ErrInvalidCredentials
	}
	*user = *account
	return nil
}

func smsIdentityHash(phone string) string {
	return common.GenerateHMACWithKey([]byte("sms-identity-v1:"+common.SessionSecret), phone)
}

func reserveSMSWindow(c *gin.Context, key string, seconds int64, limit int) bool {
	n, err := common.RDB.Eval(c.Request.Context(),
		`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],ARGV[1]) end; return n`,
		[]string{key}, seconds).Int()
	return err == nil && n <= limit
}

func (r *smsAuthRequest) valid() bool {
	r.Phone = strings.TrimPrefix(strings.TrimSpace(r.Phone), "+86")
	if !smsPhoneFormat.MatchString(r.Phone) {
		return false
	}
	return r.Binding == "" && (r.Mode == "reset" || (r.Mode == "register" && common.RegisterEnabled))
}

func validateSMSUsername(c *gin.Context, r *smsAuthRequest) bool {
	if r.Mode != "register" {
		return true
	}
	r.Username = strings.TrimSpace(r.Username)
	if !smsUsernameFormat.MatchString(r.Username) {
		smsAuthError(c, http.StatusBadRequest, "Username must be 3 to 20 letters, digits or underscores and start with a letter")
		return false
	}
	taken, err := model.CheckUserExistOrDeleted(r.Username, "")
	if err != nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Could not check username availability")
		return false
	}
	if taken {
		smsAuthError(c, http.StatusConflict, "Username is already taken")
		return false
	}
	return true
}

func SendSMSAuthentication(c *gin.Context) {
	var r smsAuthRequest
	if !smsAuthEnabled() {
		smsAuthError(c, http.StatusNotFound, "Phone authentication is disabled")
		return
	}
	if common.DecodeJson(c.Request.Body, &r) != nil || !r.valid() {
		smsAuthError(c, http.StatusBadRequest, "Invalid phone authentication request")
		return
	}
	if !validateSMSUsername(c, &r) {
		return
	}
	s := smsChallenge{PhoneHash: smsIdentityHash(r.Phone)}
	p, err := smsProvider()
	if err != nil || !common.RedisEnabled || common.RDB == nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Phone verification is unavailable")
		return
	}
	ctx := c.Request.Context()
	for _, key := range []string{"ip:" + c.ClientIP(), "phone:" + s.PhoneHash} {
		ok, err := common.RDB.SetNX(ctx, "sms:send:"+key, "1", time.Minute).Result()
		if err != nil || !ok {
			smsAuthError(c, http.StatusTooManyRequests, "Please wait before requesting another SMS")
			return
		}
	}
	if !reserveSMSWindow(c, "sms:hour:ip:"+c.ClientIP(), 3600, 12) ||
		!reserveSMSWindow(c, "sms:day:phone:"+s.PhoneHash, 86400, 8) ||
		!reserveSMSWindow(c, "sms:day:site", 86400, common.GetEnvOrDefault("SMS_DAILY_LIMIT", 500)) {
		smsAuthError(c, http.StatusTooManyRequests, "Please wait before requesting another SMS")
		return
	}
	s.OutID, err = common.GenerateKey()
	if err != nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Phone verification is unavailable")
		return
	}
	data, err := common.Marshal(s)
	if err != nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Phone verification is unavailable")
		return
	}
	token, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: smsChallengePurpose, Intent: r.Mode,
		Payload: string(data), ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	if err != nil || p.Send(ctx, r.Phone, s.OutID) != nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Could not send a verification code")
		return
	}
	setAuthNoStore(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"challenge": token}})
}

func VerifySMSAuthentication(c *gin.Context) {
	var r smsAuthRequest
	if !smsAuthEnabled() {
		smsAuthError(c, http.StatusNotFound, "Phone authentication is disabled")
		return
	}
	if common.DecodeJson(c.Request.Body, &r) != nil || !r.valid() || !smsCodeFormat.MatchString(r.Code) {
		smsAuthError(c, http.StatusBadRequest, "Invalid phone or verification code")
		return
	}
	if n := utf8.RuneCountInString(r.Password); n < 8 || n > 20 || strings.TrimSpace(r.Password) == "" {
		smsAuthError(c, http.StatusBadRequest, "Password must contain 8 to 20 characters")
		return
	}
	if !validateSMSUsername(c, &r) {
		return
	}
	match := model.AuthFlowMatch{Purpose: smsChallengePurpose, Intent: r.Mode}
	flow, err := model.GetAuthFlow(r.Challenge, match)
	var s smsChallenge
	if err != nil || common.UnmarshalJsonStr(flow.Payload, &s) != nil ||
		s.PhoneHash != smsIdentityHash(r.Phone) {
		smsAuthError(c, http.StatusBadRequest, "Request a new verification code")
		return
	}
	p, err := smsProvider()
	if err != nil || !common.RedisEnabled || common.RDB == nil {
		smsAuthError(c, http.StatusServiceUnavailable, "Phone verification is unavailable")
		return
	}
	ctx := c.Request.Context()
	key := "sms:verify:" + strconv.FormatInt(flow.Id, 10)
	if !reserveSMSWindow(c, key, 300, 5) {
		smsAuthError(c, http.StatusTooManyRequests, "Request a new verification code")
		return
	}
	if ok, err := p.Verify(ctx, r.Phone, s.OutID, r.Code); err != nil || !ok {
		smsAuthError(c, http.StatusBadRequest, "Invalid or expired verification code")
		return
	}
	if r.Mode == "reset" {
		userID, err := model.ResetSMSPassword(r.Challenge, match, s.PhoneHash, r.Password)
		if err != nil {
			smsAuthError(c, http.StatusBadRequest, "Could not reset the password for this phone number")
			return
		}
		if err := model.PublishUserAuthCache(userID); err != nil {
			common.SysError("could not publish SMS password reset auth version")
		}
		if _, err := model.RevokeAllUserSessions(userID, "password_reset"); err != nil {
			common.SysError("could not mark old sessions revoked after SMS password reset")
		}
		setAuthNoStore(c)
		c.JSON(http.StatusOK, gin.H{"success": true})
		return
	}
	var user model.User
	var inviteID int
	if r.Mode == "register" {
		inviteID, _ = model.GetUserIdByAffCode(r.Invite)
		registration, err := beginIPRegistration(c)
		if err != nil {
			return
		}
		defer func() { registration.Finish(user.Id) }()
	}
	_, err = model.ConsumeAuthFlowWithAction(r.Challenge, match, func(tx *gorm.DB, _ *model.AuthFlow) error {
		user = model.User{Username: r.Username, Password: r.Password, DisplayName: r.Username, Role: common.RoleCommonUser, InviterId: inviteID}
		if err := user.InsertWithTx(tx, inviteID); err != nil {
			return err
		}
		return tx.Create(&model.SMSIdentity{UserID: user.Id, PhoneHash: s.PhoneHash}).Error
	})
	if err != nil {
		user.Id = 0
		if !validateSMSUsername(c, &r) {
			return
		}
		smsAuthError(c, http.StatusConflict, "Could not sign in with this phone number")
		return
	}
	user.FinishInsert(inviteID)
	setupLogin(&user, nil, c)
}
