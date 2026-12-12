package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type HTTPServer = http.Server
type Listener = net.Listener
type Logger = log.Logger

const Millisecond = 1000000

func httpServerListen(server *http.Server) error {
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

func httpServerNew(address string, handler http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute,
		MaxHeaderBytes: 65536, ErrorLog: log.New(os.Stderr, "http: ", log.LstdFlags),
	}
}

func httpServerShutdown(server *HTTPServer, context Context) Error {
	return server.Shutdown(context)
}

func httpServerServe(server *HTTPServer, listener Listener) Error {
	return server.Serve(listener)
}

func httpServerClose(server *HTTPServer) Error {
	return server.Close()
}

func httpServerClosed() Error {
	return http.ErrServerClosed
}
