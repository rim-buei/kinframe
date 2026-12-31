package library

import (
	"context"
	"fmt"
	"testing"

	"github.com/rim-buei/kinframe/internal/validation"
)

func TestAlbumFailureLabels(t *testing.T) {
	for state, want := range map[string]string{stateArchiving: "Archive failed", stateRestoring: "Restore failed"} {
		al := album{task: task{State: state}}
		failTask(&al)
		if al.State != stateFailed || al.StorageStatus() != want || japanese[want] == "" {
			t.Fatal("lost failed operation", al)
		}
		al.finish(stateHot)
		if al.FailedTransition != "" || al.StorageStatus() != stateHot {
			t.Fatal("stale failure", al)
		}
	}
	legacy := album{task: task{State: stateFailed}}
	if legacy.StorageStatus() != "Storage change failed" {
		t.Fatal("guessed old operation")
	}
}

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
