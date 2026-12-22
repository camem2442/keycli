package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/effectgateway/providers"
)

// runDelegatedReleaseHost serves the protected local Unix socket for one
// enrolled MockTimer production release. It never listens on TCP and never
// prints credential values or protected paths.
func runDelegatedReleaseHost(configPath string) {
	if configPath == "" {
		log.Fatal("invalid or unsafe delegated release host configuration")
	}
	host, err := providers.LoadDelegatedReleaseHost(configPath)
	if err != nil || host == nil || host.Release == nil {
		log.Fatal("invalid or unsafe delegated release host configuration")
	}
	server, err := effectgateway.NewDelegatedReleaseIPCServer(effectgateway.DelegatedReleaseIPCOptions{
		Release: host.Release, Path: host.SocketPath, UID: host.SocketUID,
	})
	if err != nil {
		log.Fatal("invalid or unsafe delegated release socket configuration")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	log.Print("delegated release host listening on protected local socket")
	if err := server.Serve(ctx); err != nil {
		log.Fatal("delegated release host serve failed")
	}
}
