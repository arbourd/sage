package main

import (
	"context"
	"os"

	"github.com/spf13/sage/cmd"
)

func main() {
	os.Exit(run())
}

// run owns every defer so signal cleanup always executes before os.Exit.
func run() int {
	ctx, stop := cmd.SignalContext(context.Background())
	defer stop()

	root := cmd.NewRootCmd()
	err := root.ExecuteContext(ctx)
	return cmd.HandleError(os.Stderr, ctx, err, os.Args[1:])
}
