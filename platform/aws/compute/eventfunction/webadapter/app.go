package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"time"
)

const (
	endpointVariable = "AWS_LAMBDA_HTTP_ENDPOINT"
	dialInterval     = 5 * time.Millisecond
)

type app struct {
	exited <-chan error
}

func startApp(ctx context.Context, command []string, address string) (*app, error) {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = os.Getenv("LAMBDA_TASK_ROOT")
	cmd.Env = append(os.Environ(), endpointVariable+"="+address)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the app can't start: %w", err)
	}

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	for {
		if connection, err := net.DialTimeout("tcp", address, time.Second); err == nil {
			return &app{exited: exited}, connection.Close()
		}
		select {
		case err := <-exited:
			return nil, fmt.Errorf("the app exited before it listened for requests: %v", err)
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-time.After(dialInterval):
		}
	}
}

func (a *app) wait() error { return <-a.exited }
