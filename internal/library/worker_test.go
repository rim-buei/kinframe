package library

import (
	"context"
	"fmt"
	"testing"

	"github.com/rim-buei/kinframe/internal/validation"
)

func TestPermanentFailure(t *testing.T) {
	for _, tc := range []struct {
		state string
		err   error
		want  bool
	}{
		{stateUploading, fmt.Errorf("decode: %w", validation.Error("invalid image")), true},
		{stateUploading, invalid, true},
		{stateUploading, context.DeadlineExceeded, false},
		{stateExport, missing, true},
		{stateExport, denied, true},
		{stateExport, context.Canceled, false},
		{stateDeleting, invalid, false},
	} {
		if permanentFailure(tc.state, tc.err) != tc.want {
			t.Errorf("%s: %v", tc.state, tc.err)
		}
	}
}
