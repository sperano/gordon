package usage

import (
	"crypto/sha256"
	"os"
	"strings"
)

// accountSeparator joins a credential and an account in the name of the
// account's own copy: claude-oauth-primary is claude-oauth's account
// primary (`just kelos-claude-use primary` copies it into claude-oauth).
const accountSeparator = "-"

// account names the account whose copy, <credential>-<account>/<key>
// beside credential, holds the token whose hash is sum: "" when none or
// several do. A copy that cannot be read matches nothing. Only hashes
// are compared; no token leaves this function.
func (p *Prober) account(credential, key string, sum [sha256.Size]byte) string {
	entries, err := os.ReadDir(p.Dir)
	if err != nil {
		return ""
	}
	prefix := credential + accountSeparator
	found := ""
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok || name == "" {
			continue
		}
		token, err := p.token(e.Name(), key)
		if err != nil || sha256.Sum256([]byte(token)) != sum {
			continue
		}
		if found != "" {
			return ""
		}
		found = name
	}
	return found
}
