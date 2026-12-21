package service

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

// CanFetchSignedResult requires direct, certificate-checked access with the
// host's URL and dial-time IP policies active. Never loosen global settings.
func CanFetchSignedResult(proxy string) bool {
	f := system_setting.GetFetchSetting()
	return proxy == "" && !common.TLSInsecureSkipVerify && f.EnableSSRFProtection &&
		f.ApplyIPFilterForDomain && !f.AllowPrivateIp && GetSSRFProtectedHTTPClient() != nil
}

// Consume the body here so that even a 200 error page or interrupted download
// cannot replace an existing asset or be reused on the next MJ pass.
func StoreStudioImageResponse(id, name string, response *http.Response, limit int64) error {
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("image download returned %d", response.StatusCode)
	}
	contentType, _, _ := strings.Cut(strings.ToLower(response.Header.Get("Content-Type")), ";")
	switch strings.TrimSpace(contentType) {
	case "text/html", "application/xhtml+xml", "application/json", "text/xml", "application/xml":
		return errors.New("image download returned an error document")
	}
	return storeStudioFile(id, name, response.Body, limit, response.ContentLength)
}

func VideoStudioJobPath(id, name string) string {
	root := strings.TrimSpace(os.Getenv("VIDEO_STUDIO_DATA_DIR"))
	if root == "" {
		root = filepath.Join("data", "video-studio")
	}
	return filepath.Join(root, id, name)
}

// StoreStudioFile publishes only fully written files. Input is committed before
// the DB receipt, and results are committed before a job is marked succeeded.
func StoreStudioFile(id, name string, source io.Reader, limit int64) error {
	return storeStudioFile(id, name, source, limit, -1)
}

func storeStudioFile(id, name string, source io.Reader, limit, expected int64) error {
	if strings.HasPrefix(name, "image-") {
		reader := bufio.NewReader(source)
		head, err := reader.Peek(512)
		if err != nil && err != io.EOF {
			return errors.New("incomplete image data")
		}
		prefix := bytes.TrimSpace(head)
		if len(prefix) == 0 || bytes.ContainsAny(prefix[:1], "<{[") {
			return errors.New("empty image or error document")
		}
		source = reader
	}
	path := VideoStudioJobPath(id, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".partial-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return err
	}
	if limit > 0 {
		source = io.LimitReader(source, limit+1)
	}
	size, err := io.Copy(file, source)
	if err != nil {
		return err
	}
	if limit > 0 && size > limit {
		return fmt.Errorf("studio media exceeds the configured download limit")
	}
	if expected > 0 && size != expected {
		return errors.New("incomplete image download")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
