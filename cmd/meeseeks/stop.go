package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/GustavoCaso/meeseeks/internal/api"
	"github.com/GustavoCaso/meeseeks/internal/logger"
)

func stopCommand(args []string, _ *logger.Logger) error {
	fs := flag.NewFlagSet("stop", flag.ExitOnError)
	timeout := fs.String(
		"timeout",
		"5s",
		"Time to wait for the program to exit. If exceeded, the program is killed and an error is returned",
	)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: meeseeks stop [options] <program_name>\n\n")
		fmt.Fprintf(os.Stderr, "Stop a specific program\n")
		fmt.Fprintf(os.Stderr, "Options:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() == 0 {
		fs.Usage()
		return errors.New("program name required")
	}

	programName := fs.Arg(0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := api.NewClient(getSocketPath())
	resp, err := client.Stop(ctx, programName, *timeout)
	if err != nil {
		return err
	}

	if !resp.Success {
		return fmt.Errorf("%s", resp.Error)
	}

	fmt.Fprintln(os.Stdout, resp.Data)
	return nil
}
