//go:build minimal

package dnsserver

import (
	"context"
	"errors"
	"net"
)

// errMinimal is the error of every use: this build has no DNS server.
var errMinimal = errors.New("LISTEN_ADDR_DNS: this is the minimal build, which has no DNS server; use the full build or set it to off")

// Server is not available in this build, so that it does not need the DNS library.
type Server struct{}

// New always fails, so that the app does not run without the DNS server that the radios need.
func New(Options) (*Server, error) { return nil, errMinimal }

// Listen always fails.
func (*Server) Listen(string) error { return errMinimal }

// Addr is not available.
func (*Server) Addr() net.Addr { return nil }

// Serve always fails.
func (*Server) Serve() error { return errMinimal }

// Shutdown does nothing.
func (*Server) Shutdown(context.Context) error { return nil }
