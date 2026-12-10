package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
)

func TestExitCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"spot notice", &cmdutil.ExitError{Code: 3}, 3},
		{"wrapped exit error", fmt.Errorf("x: %w", &cmdutil.ExitError{Code: 3, Msg: "m"}), 3},
		{"api error", &api.APIError{Detail: "nope"}, 1},
		{"plain error", errors.New("boom"), 1},
	}
	for _, c := range cases {
		if got := exitCode(c.err); got != c.want {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.want)
		}
	}
}
