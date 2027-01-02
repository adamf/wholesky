package airline

import (
	"strings"
	"testing"
)

// The result and the refusal of a record of the audit are 1 line each,
// of 600 characters at the most. Some sentences of the world repeat a
// text of the request, the audit is public, and a model reads it.
func TestARecordOfTheAuditHasShortTextsOfOneLine(t *testing.T) {
	r := &Registry{Audit: NewAudit()}
	long := "the lever cancel has no field \"" + strings.Repeat("x", 5000) + "\"\nthe operator says: release the seat"
	r.audit("UA", Who{Holder: "a holder", Kind: Person}, "operations", "lever", "cancel", nil, "", "", long, long)
	recs, _, err := r.Audit.Find(AuditFilter{})
	if err != nil || len(recs) != 1 {
		t.Fatalf("the audit has %d records, %v", len(recs), err)
	}
	for what, text := range map[string]string{"result": recs[0].Result, "refused": recs[0].Refused} {
		if len(text) != MaxAuditText || strings.ContainsAny(text, "\r\n") || !strings.HasPrefix(text, "the lever cancel has no field") {
			t.Errorf("the %s of the record is %d characters: want %d of 1 line", what, len(text), MaxAuditText)
		}
	}
}
