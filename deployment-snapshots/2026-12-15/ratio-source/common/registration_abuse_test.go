package common

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistrationAbuseCanonicalIP(t *testing.T) {
	for _, test := range []struct {
		raw     string
		want    string
		watched bool
	}{
		{"2.27.98.204", "2.27.98.204", true},
		{"::ffff:2.27.98.204", "2.27.98.204", true},
		{"2a0c:b641:0614:01e5:0:0:0:1", "2a0c:b641:614:1e5::1", true},
		{"203.0.113.20", "203.0.113.20", false},
	} {
		t.Run(test.raw, func(t *testing.T) {
			ip, err := CanonicalRegistrationIP(test.raw)
			require.NoError(t, err)
			assert.Equal(t, test.want, ip)
			_, watched := RegistrationAbuseWatchedIP(test.raw)
			assert.Equal(t, test.watched, watched)
		})
	}
	for _, invalid := range []string{"", "2.27.98.204, 127.0.0.1", "fe80::1%eth0", "not-an-ip"} {
		_, err := CanonicalRegistrationIP(invalid)
		require.Error(t, err)
	}
	assert.True(t, RegistrationAbuseProtectedUser(227))
	assert.False(t, RegistrationAbuseProtectedUser(399))
}
