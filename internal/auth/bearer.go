package auth

import (
	"net/http"
	"strings"
)

// bearerScheme is the only Authorization scheme BearerToken takes (RFC
// 6750), compared without case.
const bearerScheme = "bearer"

// BearerToken is the token, trimmed, of exactly one Authorization header
// of the Bearer scheme; "" for none, several, or another scheme. Every
// token-authenticated listener (the API token listener, the MCP server,
// the message and session handlers) reads its token with it.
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
