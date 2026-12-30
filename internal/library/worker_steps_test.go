package library

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestWorkerStopsBeforeNextLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		steps := 0
		err := runSteps(ctx, func() (bool, error) {
			steps++
			time.Sleep(50 * time.Second)
			return true, nil
		})
		if err != nil || steps != 5 || ctx.Err() != nil {
			t.Fatalf("steps=%d err=%v context=%v", steps, err, ctx.Err())
		}
	})
}
