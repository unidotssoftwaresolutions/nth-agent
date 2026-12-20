package drive

import (
	"context"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// deskOver is a Desk over a phone that answers so, on a computer that is so. It is the one part of 0.8.1's records (as_0_8_1_left_it_test.go)
// that is not as it was in its tree, where a Desk had no driver and held these functions itself.
func deskOver(t *testing.T, asks answers, computer android.Where, readAhead bool) (*Desk, *kept) {
	t.Helper()
	log := &kept{}
	probe := android.Probe{Enabled: true, Run: func(ctx context.Context, args ...string) (string, error) {
		out, err := asks(ctx, args, "")
		return string(out), err
	}}
	d := &Desk{
		Driver: &Android{
			Ask: func(ctx context.Context, q android.Question) ([]byte, error) { return asks(ctx, q.Args, q.Input) },
			Probe: func(ctx context.Context) inventory.Outcome { // with the program's own limit
				ctx, stop := context.WithTimeout(ctx, 20*time.Second)
				defer stop()
				return probe.Outcome(ctx)
			},
			StillOffered: probe.StillOffered,
			Now:          time.Now,
			ReadAhead:    readAhead,
			Computer:     func() android.Where { return computer },
		},
		Hold: func(string) (func(), error) { return func() {}, nil },
		Log:  log,
		Now:  time.Now,
	}
	t.Cleanup(d.LetGo)
	return d, log
}
