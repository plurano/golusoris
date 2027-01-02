// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package scaffold

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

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

// bumpGolusoris upgrades the framework module in the current working directory to version.
func bumpGolusoris(cmd *cobra.Command, version string) error {
	pkg := "github.com/golusoris/golusoris"
	return bumpFramework(cmd.Context(), pkg, version)
}

// notifyBumpSignals cancels the returned context when os.Interrupt or syscall.SIGTERM arrives.
func notifyBumpSignals(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}

// bumpFramework migrates moved module paths when pkg has moved, then fetches pkg@version and tidies.
func bumpFramework(ctx context.Context, pkg, version string) error {
	sigCtx, stop := notifyBumpSignals(ctx)
	defer stop()
	runner, err := scaffold.NewRunner(sigCtx)
	if err != nil {
		return err //nolint:wrapcheck // internal/scaffold already wraps once with "scaffold: ...".
	}
	version = normalizeBumpVersion(version)
	migrated, err := migrateMovedModule(sigCtx, runner, pkg, version)
	if err != nil {
		return err
	}
	if !migrated {
		if unmovedErr := runUnmovedBump(sigCtx, runner, pkg, version); unmovedErr != nil {
			return unmovedErr
		}
	}

	fmt.Printf("\nBumped %s to %s.\n", pkg, version)
	fmt.Printf("Check docs/migrations/ in the framework repo for breaking-change notes.\n")
	return nil
}

// runUnmovedBump fetches pkg@version and runs `go mod tidy`, halting before subsequent commands on cancellation.
func runUnmovedBump(ctx context.Context, runner *scaffold.Runner, pkg, version string) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("scaffold: bump interrupted: %w", ctxErr)
	}
	target := pkg + "@" + version
	fmt.Printf("Running: go get %s\n", target)
	out, getErr := runGoCommand(ctx, runner, "get", target)
	// Stop on exec.ErrWaitDelay too, since a descendant of go get may still be writing go.mod.
	if getErr != nil {
		return commandError("go get "+target, getErr, out)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("scaffold: bump interrupted: %w", ctxErr)
	}
	fmt.Printf("Running: go mod tidy\n")
	out, tidyErr := runGoCommand(ctx, runner, "mod", "tidy")
	if tidyErr != nil {
		return commandError("go mod tidy", tidyErr, out)
	}
	return nil
}

// normalizeBumpVersion prefixes explicit semantic versions with "v".
func normalizeBumpVersion(version string) string {
	if version != "latest" && !strings.HasPrefix(version, "v") {
		return "v" + version
	}
	return version
}

// runGoCommand executes `go` with args under the runner's default timeout and diagnostic cap.
func runGoCommand(ctx context.Context, runner *scaffold.Runner, args ...string) (string, error) {
	return runner.Run(ctx, scaffold.Command{Name: "go", Args: args}) //nolint:wrapcheck // commandError unwraps the runner prefix.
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
