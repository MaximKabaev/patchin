// Command patchin-helper is the app the person downloads.
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/MaximKabaev/patchin/internal/helper"
)

// Set at build time.
var (
	server  = "https://patchin.chattr-app.com"
	version = "dev"
)

func main() {
	log.SetFlags(0)
	path, _ := os.Executable()
	h := helper.New(server, helper.CodeFromPath(path), version)
	ui, err := helper.NewUI(h)
	if err != nil {
		log.Fatal(err)
	}
	go ui.Serve()
	// Say who is helping from the first moment, but do not wait long for it.
	load := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return h.LoadOperator(ctx)
	}
	if load() != nil {
		go func() {
			for range 20 {
				time.Sleep(3 * time.Second)
				if load() == nil {
					return
				}
			}
		}()
	}
	if err := helper.Open(ui.URL()); err != nil {
		log.Printf("Open this page to continue: %s", ui.URL())
	}
	<-h.Finished()
	time.Sleep(3 * time.Second) // let the page show that it is over
	ui.Close()
}
