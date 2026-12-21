package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestVideoReadFileModelDispatch(t *testing.T) {
	r := gin.New()
	handler := func(c *gin.Context) {
		m, selectChannel, err := getModelRequest(c)
		require.NoError(t, err)
		require.True(t, selectChannel)
		require.Equal(t, "gpt-6.3-astra", m.Model)
		if c.Request.Method == http.MethodPost {
			body, err := c.GetRawData()
			require.NoError(t, err)
			require.Equal(t, "unchanged", string(body))
		}
		c.Status(http.StatusNoContent)
	}
	r.POST("/v1/files", handler)
	r.DELETE("/v1/files/:id", handler)
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/v1/files?model=override", strings.NewReader("unchanged")),
		httptest.NewRequest(http.MethodDelete, "/v1/files/file-vr-test", nil),
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusNoContent, w.Code)
	}
}
