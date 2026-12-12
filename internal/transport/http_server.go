package transport

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const Millisecond = 1000000

func HTTPServerListen(server *http.Server) error {
	if !strings.HasSuffix(server.Addr, ":0") {
		return server.ListenAndServe()
	}
	// A caller requesting an ephemeral port needs its assigned number before sending requests.
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	fmt.Println(listener.Addr().(*net.TCPAddr).Port)
	return server.Serve(listener)
}

func HTTPServerNew(address string, handler http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute,
		MaxHeaderBytes: 65536, ErrorLog: log.New(os.Stderr, "http: ", log.LstdFlags),
	}
}

func HTTPServerShutdown(server *http.Server, ctx context.Context) error {
	return server.Shutdown(ctx)
}

func HTTPServerServe(server *http.Server, listener net.Listener) error {
	return server.Serve(listener)
}

func HTTPServerClose(server *http.Server) error {
	return server.Close()
}

func HTTPServerClosed() error {
	return http.ErrServerClosed
}
