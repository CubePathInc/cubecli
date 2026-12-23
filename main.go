package main

import (
	"errors"
	"os"

	"github.com/CubePathInc/cubecli/cmd"
	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
)

// exitCode prints the error and returns the exit status of the program: the code of an
// ExitError, 1 for anything else.
func exitCode(err error) int {
	var exitErr *cmdutil.ExitError
	if errors.As(err, &exitErr) {
		if exitErr.Msg != "" {
			output.PrintError(exitErr.Msg)
		}
		return exitErr.Code
	}
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		if api.LimitedSeen() {
			output.PrintError(api.LimitedMessage(apiErr))
		} else {
			output.PrintError(apiErr.Detail)
		}
	} else {
		output.PrintError(err.Error())
	}
	return 1
}

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(exitCode(err))
	}
}
