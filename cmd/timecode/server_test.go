package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestShutdownWaitsForActiveRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Write([]byte("finished"))
	})}
	shuttingDown := make(chan struct{})
	server.RegisterOnShutdown(func() { close(shuttingDown) })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, listener, server) }()

	client := &http.Client{Timeout: 3 * time.Second}
	callDone := make(chan string, 1)
	go func() {
		res, err := client.Get("http://" + listener.Addr().String())
		if err != nil {
			callDone <- err.Error()
			return
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			callDone <- err.Error()
			return
		}
		callDone <- string(body)
	}()
	select {
	case <-started:
	case err := <-callDone:
		t.Fatalf("request did not start: %s", err)
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}

	cancel()
	select {
	case <-shuttingDown:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not start")
	}
	select {
	case err := <-stopped:
		t.Fatalf("server stopped before request completed: %v", err)
	default:
	}
	close(release)
	if got := <-callDone; got != "finished" {
		t.Fatalf("active request returned %q", got)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}
