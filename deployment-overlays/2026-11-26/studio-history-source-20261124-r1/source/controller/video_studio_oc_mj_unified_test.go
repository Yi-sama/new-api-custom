package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioOCMJUnifiedModelParameters(t *testing.T) {
	const unified = "Midjourney-\u5168\u7cfb\u5217"
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	for _, selection := range []struct{ field, value string }{
		{"version", "8.2"}, {"version", "8.1"}, {"version", "8"},
		{"version", "7"}, {"version", "6.1"}, {"version", "6"},
		{"version", "5.2"}, {"version", "5.1"}, {"version", "5"},
		{"niji_version", "7"}, {"niji_version", "6"}, {"niji_version", "5"},
	} {
		t.Run(selection.field+"="+selection.value, func(t *testing.T) {
			fields := map[string]any{
				"prompt":        strings.Repeat("\u753b", 32768),
				selection.field: selection.value, "quality": "auto", "size": "16:9",
				"images": []any{"https://a.invalid/1.png", "https://a.invalid/2.png",
					"https://a.invalid/3.png", "https://a.invalid/4.png", "https://a.invalid/5.png"},
			}
			body, contentType, path, err := studioOCMJBody(c, fields, unified)
			require.NoError(t, err)
			assert.Equal(t, "application/json", contentType)
			assert.Equal(t, "/images/midjourney/generations", path)
			raw, err := io.ReadAll(body)
			require.NoError(t, err)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(raw, &payload))
			assert.Equal(t, unified, payload["model"])
			assert.Equal(t, fields["prompt"], payload["prompt"])
			assert.Equal(t, selection.value, payload[selection.field])
			assert.Equal(t, "auto", payload["quality"])
			assert.Equal(t, float64(1), payload["n"])
			assert.Equal(t, false, payload["stream"])
			assert.Len(t, payload["images"], 5)
			otherField := "niji_version"
			if selection.field == otherField {
				otherField = "version"
			}
			assert.NotContains(t, payload, otherField)
		})
	}
	t.Run("default version supports existing HD control", func(t *testing.T) {
		body, _, _, err := studioOCMJBody(c, map[string]any{"prompt": "fixture", "hd": true}, unified)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, common.DecodeJson(body, &payload))
		assert.Equal(t, "8.2", payload["version"])
		assert.Equal(t, true, payload["hd"])
	})
	for _, scenario := range []struct {
		name   string
		fields map[string]any
	}{
		{"prompt over limit", map[string]any{"prompt": strings.Repeat("x", 32769)}},
		{"invalid version", map[string]any{"prompt": "fixture", "version": "9"}},
		{"invalid niji", map[string]any{"prompt": "fixture", "niji_version": "8"}},
		{"conflicting versions", map[string]any{"prompt": "fixture", "version": "8.2", "niji_version": "7"}},
		{"six references", map[string]any{"prompt": "fixture", "images": []any{"1", "2", "3", "4", "5", "6"}}},
		{"niji HD conflict", map[string]any{"prompt": "fixture", "niji_version": "7", "hd": true}},
		{"n must stay one task", map[string]any{"prompt": "fixture", "n": 4}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			_, _, _, err := studioOCMJBody(c, scenario.fields, unified)
			require.Error(t, err)
		})
	}
}
