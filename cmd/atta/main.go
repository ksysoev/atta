package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ksysoev/atta/pkg/cmd"
)

var (
	version = "dev"
	name    = "atta"
)

// main executes the entry point of the application, delegating to runApp for command execution and lifecycle management.
func main() {
	os.Exit(runApp())
}

// runApp initializes and executes the root command and manages lifecycle signals gracefully.
// It listens for termination signals (SIGINT, SIGTERM) to cancel the command's context.
// It returns the process exit code: 0 on success, 1 on error, 2 on a usage error.
func runApp() int {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	command := cmd.InitCommand(cmd.BuildInfo{
		Version: version,
		AppName: name,
	})

	return cmd.Execute(ctx, command)
}
