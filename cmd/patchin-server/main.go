// Command patchin-server is the relay.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MaximKabaev/patchin/internal/relay"
)

func main() {
	public := flag.String("public", "127.0.0.1:3400", "address for the website and helpers, behind a TLS proxy")
	admin := flag.String("admin", "127.0.0.1:3401", "address for the operator API; keep it on loopback")
	flag.Parse()
	log.SetFlags(0)

	r, err := relay.New(relay.Config{
		PublicURL:  env("PATCHIN_URL", "http://"+*public),
		Operator:   env("PATCHIN_OPERATOR", "PatchIn support"),
		OperatorRu: os.Getenv("PATCHIN_OPERATOR_RU"),
		DataDir:    env("PATCHIN_DATA", "data"),
		Token:      os.Getenv("PATCHIN_TOKEN"),
	})
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go r.Run(ctx)

	servers := []*http.Server{
		{Addr: *public, Handler: r.Public(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute},
		{Addr: *admin, Handler: r.Admin(), ReadHeaderTimeout: 10 * time.Second},
	}
	for _, s := range servers {
		go func() {
			log.Printf("listening on %s", s.Addr)
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}()
	}
	<-ctx.Done()
	bye, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range servers {
		s.Shutdown(bye)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
