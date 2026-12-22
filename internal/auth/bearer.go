package auth

import (
	"net/http"
	"strings"
)

// bearerScheme is the only Authorization scheme BearerToken takes (RFC
// 6750), compared without case.
const bearerScheme = "bearer"

// BearerToken is the token, trimmed, of exactly one Authorization header
// of the Bearer scheme; "" for none, several, or another scheme. The API
// token listener, the MCP server and the message and session handlers
// read their token with it; the Alertmanager intake does not (its source
// entry checks the exact bearerPrefix).
func BearerToken(h http.Header) string {
	values := h.Values(BearerHeader)
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, bearerScheme) {
		return ""
	}
	return strings.TrimSpace(token)
}
