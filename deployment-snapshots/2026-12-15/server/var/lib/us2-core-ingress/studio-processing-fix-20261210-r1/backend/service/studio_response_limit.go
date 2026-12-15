package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/constant"
)

// StudioRelayResponseLimit bounds the wire envelope, not the decoded media.
// Base64 needs four bytes per three media bytes, plus room for JSON metadata.
// Keep an aggregate response bound rather than multiplying memory by image n.
func StudioRelayResponseLimit(image bool) int64 {
	limit := int64(constant.MaxFileDownloadMB) * 1024 * 1024
	if limit > 0 && image {
		return ((limit+2)/3)*4 + 64*1024
	}
	return limit
}

func LimitStudioResponse(body io.ReadCloser, image bool) io.ReadCloser {
	limit := StudioRelayResponseLimit(image)
	if limit <= 0 {
		return body
	}
	return &studioResponseBody{ReadCloser: http.MaxBytesReader(nil, body, limit), limit: limit}
}

type studioResponseBody struct {
	io.ReadCloser
	limit int64
}

func (body *studioResponseBody) Read(p []byte) (int, error) {
	n, err := body.ReadCloser.Read(p)
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		err = fmt.Errorf("upstream response body exceeds studio limit (%d bytes)", body.limit)
	}
	return n, err
}
