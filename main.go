package main

import (
	"errors"
	"os"

	"github.com/CubePathInc/cubecli/cmd"
	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
)

func main() {
	if err := cmd.Execute(); err != nil {
		var exitErr *cmdutil.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.Msg != "" {
				output.PrintError(exitErr.Msg)
			}
			os.Exit(exitErr.Code)
		}
		var apiErr *api.APIError
		if errors.As(err, &apiErr) {
			output.PrintError(apiErr.Detail)
		} else {
			output.PrintError(err.Error())
		}
		os.Exit(1)
	}
}
