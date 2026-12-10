package doctor

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestTokenExpiryStatus(t *testing.T) {
	payload := func(json string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(json))
	}
	for _, tc := range []struct {
		name  string
		token any
		want  CheckStatus
	}{
		{"missing", nil, StatusWarn},
		{"malformed", "invalid", StatusWarn},
		{"missing expiry", payload(`{"sub":"user"}`) + ".sig", StatusWarn},
		{"expired", payload(`{"exp":99}`) + ".sig", StatusWarn},
		{"at expiry", payload(`{"exp":100}`) + ".sig", StatusWarn},
		{"valid", payload(`{"exp":101}`) + ".sig", StatusOk},
		{"valid JWT", "header." + payload(`{"exp":101}`) + ".sig", StatusOk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := tokenExpiryStatus(tc.token, time.Unix(100, 0)); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}
