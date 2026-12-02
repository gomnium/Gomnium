// This local-only demo uses a simulated issuer and ephemeral test accounts.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gomnium/gomnium/auth/internal/testing/example"
	"github.com/gomnium/gomnium/auth/internal/testing/issuer"
)

func main() {
	password := os.Getenv("GOMNIUM_DEMO_PASSWORD")
	if len(password) < 15 {
		log.Fatal("Set GOMNIUM_DEMO_PASSWORD to a demo passphrase of at least 15 bytes")
	}
	i := issuer.New()
	defer i.Close()
	a, e := example.New("http://127.0.0.1:8080", password, i)
	if e != nil {
		log.Fatal("Demo configuration failed")
	}
	s := &http.Server{Addr: "127.0.0.1:8080", Handler: a.Handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute}
	log.Print("Local demo listening at http://127.0.0.1:8080; login identifier: demo")
	if e = s.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		log.Fatal("Demo server stopped")
	}
}
