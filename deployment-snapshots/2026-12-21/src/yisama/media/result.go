// Package media keeps the provider-to-storage handoff separate from ordinary
// authenticated gateway traffic.
package media

import (
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	r2Host      = regexp.MustCompile(`^[a-f0-9]{32}\.r2\.cloudflarestorage\.com(:443)?$`)
	r2Signature = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// AllowSignedResultRedirect is installed on a request-local copy of the
// protected client, only for reconstructed provider media endpoints.
func AllowSignedResultRedirect(client *http.Client, validate func(*http.Request) error, rejected error) {
	channelCheck := client.CheckRedirect
	client.Jar = nil
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) == 0 || req.URL == nil || via[0].URL.Scheme != "https" {
			return rejected
		}
		// Never follow another redirect from storage, even to the same host.
		// net/http can otherwise rebuild headers from the initial request.
		if len(via) > 1 && r2Host.MatchString(via[len(via)-1].URL.Host) {
			return rejected
		}
		if req.URL.Host == via[0].URL.Host && req.URL.Scheme == "https" && channelCheck != nil {
			return channelCheck(req, via)
		}
		if len(via) != 1 || req.Response == nil || req.Response.StatusCode != http.StatusTemporaryRedirect ||
			(req.Method != http.MethodGet && req.Method != http.MethodHead) || req.Method != via[0].Method ||
			!signedResult(req.URL, time.Now()) {
			return rejected
		}
		// A forward proxy resolves its own targets, bypassing the protected dialer.
		for _, hop := range []*http.Request{via[0], req} {
			if proxy, err := http.ProxyFromEnvironment(hop); err != nil || proxy != nil {
				return rejected
			}
		}
		if validate(req) != nil {
			return rejected
		}
		// Start with an empty header map. Never send the API key, provider
		// cookies, Referer or caller-defined headers to object storage.
		req.Header = make(http.Header)
		for _, header := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
			if value := via[0].Header.Get(header); value != "" {
				req.Header.Set(header, value)
			}
		}
		req.Host, req.Body, req.GetBody, req.ContentLength = "", http.NoBody, nil, 0
		return nil
	}
}

// Storage error documents must never be published as finished videos.
func ValidVideoResultType(resp *http.Response) bool {
	if resp.Request == nil || resp.Request.URL == nil || !r2Host.MatchString(resp.Request.URL.Host) {
		return true
	}
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return err == nil && (contentType == "video/mp4" || contentType == "application/octet-stream")
}

// Check the shape and expiry without rewriting the query. R2 verifies the signature.
func signedResult(u *url.URL, now time.Time) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || len(u.String()) > 64<<10 ||
		!r2Host.MatchString(u.Host) || strings.ContainsAny(u.Path, "\\\r\n\x00") {
		return false
	}
	bucket, object, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	if bucket == "" || object == "" {
		return false
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for _, key := range []string{"X-Amz-Algorithm", "X-Amz-Date", "X-Amz-Credential", "X-Amz-SignedHeaders", "X-Amz-Expires", "X-Amz-Signature"} {
		if len(q[key]) != 1 || q.Get(key) == "" {
			return false
		}
	}
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || q.Get("X-Amz-SignedHeaders") != "host" ||
		!r2Signature.MatchString(q.Get("X-Amz-Signature")) {
		return false
	}
	issued, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
	if err != nil {
		return false
	}
	lifetime, err := strconv.ParseUint(q.Get("X-Amz-Expires"), 10, 32)
	return err == nil && lifetime > 0 && lifetime <= 7*24*60*60 && now.Before(issued.Add(time.Duration(lifetime)*time.Second))
}
