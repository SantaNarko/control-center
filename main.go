package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	cleanupOldUpdate()
	quiet := len(os.Args) > 1 && os.Args[1] == "--hidden"
	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		// already running: just open the page
		if !quiet {
			openBrowser(fmt.Sprintf("http://localhost:%d/", port))
		}
		return
	}
	s := &Server{}
	s.load()
	s.event("info", "Control Center started")
	runAtLogin()
	go s.watch()
	if !quiet {
		go func() { time.Sleep(500 * time.Millisecond); openBrowser(fmt.Sprintf("http://localhost:%d/", port)) }()
	}
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	srv.Serve(ln)
}
