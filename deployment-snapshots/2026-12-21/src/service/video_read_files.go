package service

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const VideoReadModel = "gpt-6.3-astra"
const videoIDPrefix = "file-vr-"

// The upstream MP4 lives in one Sub2API instance for 15 minutes. Only store
// opaque handles here: callers sharing a channel must not share a file owner.
type videoBinding struct {
	user, token, channel int
	route                [32]byte
	upstream             string
	expires              time.Time
}

var stagedVideos = struct {
	sync.Mutex
	files map[string]videoBinding
}{files: make(map[string]videoBinding)}

func videoRoute(c *gin.Context) [32]byte {
	return sha256.Sum256([]byte(common.GetContextKeyString(c, constant.ContextKeyChannelBaseUrl) + "\x00" + common.GetContextKeyString(c, constant.ContextKeyChannelKey)))
}

func BindVideoReadFile(c *gin.Context, upstreamID string) (string, error) {
	now := time.Now()
	b := videoBinding{
		user:    common.GetContextKeyInt(c, constant.ContextKeyUserId),
		token:   common.GetContextKeyInt(c, constant.ContextKeyTokenId),
		channel: common.GetContextKeyInt(c, constant.ContextKeyChannelId),
		route:   videoRoute(c), upstream: upstreamID, expires: now.Add(15 * time.Minute),
	}
	if b.user <= 0 || b.token <= 0 || b.channel <= 0 || !strings.HasPrefix(upstreamID, "file-") ||
		common.GetContextKeyString(c, constant.ContextKeyChannelKey) == "" {
		return "", errors.New("invalid video binding")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	id := videoIDPrefix + hex.EncodeToString(nonce[:])
	stagedVideos.Lock()
	defer stagedVideos.Unlock()
	count := 0
	for key, old := range stagedVideos.files {
		if !now.Before(old.expires) {
			delete(stagedVideos.files, key)
		} else if old.user == b.user {
			count++
		}
	}
	if count >= 16 || len(stagedVideos.files) >= 512 {
		return "", errors.New("video staging limit reached")
	}
	stagedVideos.files[id] = b
	return id, nil
}

func ownedVideo(c *gin.Context, id string) (videoBinding, bool) {
	if !strings.HasPrefix(id, videoIDPrefix) {
		return videoBinding{}, false
	}
	stagedVideos.Lock()
	defer stagedVideos.Unlock()
	b, ok := stagedVideos.files[id]
	if !ok || !time.Now().Before(b.expires) ||
		b.user != common.GetContextKeyInt(c, constant.ContextKeyUserId) ||
		b.token != common.GetContextKeyInt(c, constant.ContextKeyTokenId) {
		return videoBinding{}, false
	}
	return b, true
}

func ResolveVideoReadFile(c *gin.Context, publicID string) (string, bool) {
	b, ok := ownedVideo(c, publicID)
	if !ok || b.channel != common.GetContextKeyInt(c, constant.ContextKeyChannelId) ||
		common.GetContextKeyInt(c, constant.ContextKeyChannelType) != constant.ChannelTypeSub2API || b.route != videoRoute(c) {
		return "", false
	}
	return b.upstream, true
}

func ForgetVideoReadFile(c *gin.Context, publicID string) {
	if _, ok := ResolveVideoReadFile(c, publicID); ok {
		stagedVideos.Lock()
		delete(stagedVideos.files, publicID)
		stagedVideos.Unlock()
	}
}

// A preference, not a channel pin: existing group, pool and eligibility
// checks still run, and ResolveVideoReadFile rechecks the final route.
func videoReadChannel(c *gin.Context) (int, bool) {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return 0, false
	}
	var id string
	switch {
	case c.Request.Method == http.MethodDelete && strings.HasPrefix(c.Request.URL.Path, "/v1/files/"):
		id = c.Param("id")
	case c.Request.Method == http.MethodPost && c.Request.URL.Path == "/v1/responses":
		stored, _ := c.Get(common.KeyBodyStorage)
		body, ok := stored.(common.BodyStorage)
		if !ok || body.Size() > 4<<20 || body.IsDisk() {
			return 0, false
		}
		data, err := body.Bytes()
		if err != nil || !bytes.Contains(data, []byte(videoIDPrefix)) {
			return 0, false
		}
		for _, m := range gjson.GetBytes(data, "input").Array() {
			if ref := m.Get(`content.#(type=="input_video_reference").file_id`); ref.Exists() {
				id = ref.String()
				break
			}
		}
	default:
		return 0, false
	}
	b, ok := ownedVideo(c, id)
	return b.channel, ok
}
