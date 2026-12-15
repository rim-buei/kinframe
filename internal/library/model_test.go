package library

import (
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"testing"
)

func TestFlatMediaAttributes(t *testing.T) {
	// Older rows include unrelated fields from other item types.
	legacy := attrs{"PK": str("A-1"), "SK": str("M-1"), "Rev": number(7), "Space": str("S-1"), "State": str("uploading"), "Work": str("pending"), "Due": number(100), "Size": number(21), "Role": str("")}
	var m mediaItem
	if err := av.UnmarshalMap(legacy, &m); err != nil {
		t.Fatal(err)
	}
	if m.PK != "A-1" || m.SK != "M-1" || m.Rev != 7 || m.Space != "S-1" || m.State != "uploading" || m.Work != "pending" || m.Due != 100 || m.Size != 21 {
		t.Fatalf("unexpected media: %+v", m)
	}
	m.finish("ready")
	out, err := av.MarshalMap(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"PK", "SK", "Rev", "Space", "State", "Size"} {
		if out[k] == nil {
			t.Errorf("missing %s", k)
		}
	}
	for _, k := range []string{"Role", "Work", "Due", "Expires"} {
		if out[k] != nil {
			t.Errorf("unexpected %s", k)
		}
	}
}
