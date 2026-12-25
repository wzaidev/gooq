// acidify-acceptance runs one explicitly authorized, redacted live plan.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/wzaidev/gooq/internal/livetest"
)

const maxPlanBytes = 1024*1024 + 1

func main() {
	path := flag.String("plan", "", "acceptance plan JSON path")
	flag.Parse()
	if *path == "" {
		fmt.Fprintln(os.Stderr, "-plan is required")
		os.Exit(2)
	}
	if err := run(context.Background(), *path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, path string) error {
	data, err := readPlan(path)
	if err != nil {
		return err
	}
	plan, err := livetest.ParsePlan(data)
	if err != nil {
		return err
	}
	report, runErr := (livetest.Runner{}).Run(ctx, plan)
	redacted, err := livetest.RedactedJSON(report)
	if err != nil {
		return err
	}
	fmt.Println(string(redacted))
	return runErr
}

func readPlan(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPlanBytes))
	if err != nil {
		return nil, err
	}
	if len(data) > 1024*1024 {
		return nil, errors.New("livetest: plan exceeds 1 MiB")
	}
	return data, nil
}
