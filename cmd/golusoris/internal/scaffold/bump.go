// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package scaffold

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/golusoris/golusoris/core/clikit"
	"github.com/golusoris/golusoris/internal/scaffold"
)

// BumpCmd returns the `golusoris bump <version>` command.
func BumpCmd() *cobra.Command {
	return clikit.Command(
		"bump", "Bump golusoris to a specific version in the current module",
		clikit.WithRunE(func(cmd *cobra.Command, args []string) error {
			version := "latest"
			if len(args) > 0 {
				version = args[0]
			}
			return bumpGolusoris(cmd, version)
		}),
	)
}

// bumpGolusoris upgrades the framework module requirement and tidies go.mod.
func bumpGolusoris(cmd *cobra.Command, version string) error {
	ctx := cmd.Context()
	runner, err := scaffold.NewRunner(ctx)
	if err != nil {
		return err //nolint:wrapcheck // internal/scaffold already wraps once with "scaffold: ...".
	}
	pkg := "github.com/golusoris/golusoris"
	if version != "latest" && !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	target := pkg + "@" + version

	fmt.Printf("Running: go get %s\n", target)
	out, err := runner.Run(ctx, scaffold.Command{Name: "go", Args: []string{"get", target}})
	// Stop on exec.ErrWaitDelay too, since a descendant of go get may still be writing go.mod.
	if err != nil {
		return commandError("go get "+target, err, out)
	}

	fmt.Printf("Running: go mod tidy\n")
	out, err = runner.Run(ctx, scaffold.Command{Name: "go", Args: []string{"mod", "tidy"}})
	if err != nil {
		return commandError("go mod tidy", err, out)
	}

	fmt.Printf("\nBumped %s to %s.\n", pkg, version)
	fmt.Printf("Check docs/migrations/ in the framework repo for breaking-change notes.\n")
	return nil
}

// commandError unwraps the runner prefix so user-facing bump failure wording remains unchanged.
func commandError(operation string, err error, diagnostics string) error {
	if cause := errors.Unwrap(err); cause != nil {
		err = cause
	}
	if diagnostics == "" {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%s: %w\n%s", operation, err, diagnostics)
}
