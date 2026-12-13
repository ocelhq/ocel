package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	address     = "127.0.0.1:3000"
	commandFile = "command.json"
)

func main() {
	api := newRuntimeAPI(os.Getenv("AWS_LAMBDA_RUNTIME_API"))
	if err := run(context.Background(), api); err != nil {
		fmt.Fprintln(os.Stderr, "ocel:", err)
		api.reportStartFailure(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, api *runtimeAPI) error {
	command, err := readCommand()
	if err != nil {
		return err
	}
	app, err := startApp(ctx, command, address)
	if err != nil {
		return err
	}
	go func() {
		err := app.wait()
		fmt.Fprintln(os.Stderr, "ocel: the app exited:", err)
		os.Exit(1)
	}()

	server := newServer(address, os.Getenv("AWS_LAMBDA_FUNCTION_VERSION"))
	for {
		invocation, err := api.next(ctx)
		if err != nil {
			return err
		}
		if err := server.answer(ctx, invocation); err != nil {
			fmt.Fprintf(os.Stderr, "ocel: %s: %v\n", invocation.requestID, err)
		}
	}
}

func readCommand() ([]string, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(executable), commandFile))
	if err != nil {
		return nil, err
	}
	var command []string
	if err := json.Unmarshal(raw, &command); err != nil || len(command) == 0 {
		return nil, fmt.Errorf("%s holds no command", commandFile)
	}
	return command, nil
}
