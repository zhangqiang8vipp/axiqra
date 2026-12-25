package mcp

import (
	"os"
	"strings"
	"testing"
)

// §149 tool descriptions and product manual must document the ACL grant / delegation revoke guards.
func TestACLRevokeGuardDocs(t *testing.T) {
	raw, err := os.ReadFile("tools_registry.go")
	if err != nil {
		t.Fatalf("read tools_registry.go: %v", err)
	}
	reg := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"revoke validates non-zero uuid and caller ceiling",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("tools_registry.go missing %q", want)
		}
	}
	for _, want := range []string{
		"Revoke: `access_manage(action='revoke')` validates before DB access",
		"grant_id and delegation_id must be non-zero uuids (400 otherwise)",
		"never revokes a role ranked above your own (403 cannot revoke a role higher than your own)",
		"a delegation can only be revoked by its delegating human or a tenant owner/admin",
	} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
	if !strings.Contains(reg, "grant validates before DB access:") || !strings.Contains(productManualMarkdown, "Access writes:") {
		t.Error("grant/invite documentation was dropped")
	}
}
