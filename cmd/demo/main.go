// O comando demo abre o painel com containers inventados, já com login feito.
// Serve para mexer nas telas sem depender do Docker.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/store"
	"github.com/thiagoa261/container-control/internal/web"
)

func main() {
	address := flag.String("addr", "127.0.0.1:8099", "endereço")
	scene := flag.String("scene", "normal", "normal, healthy, empty ou down")
	flag.Parse()

	if err := run(*address, *scene); err != nil {
		log.Fatal(err)
	}
}

func run(address, scene string) error {
	ctx := context.Background()

	dir, err := os.MkdirTemp("", "container-control-demo")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	db, err := store.Open(filepath.Join(dir, "demo.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	if err := db.SetUser(ctx, "thiago", ""); err != nil {
		return err
	}

	user, err := db.UserByName(ctx, "thiago")
	if err != nil {
		return err
	}

	if scene == "normal" {
		if err := addSampleData(ctx, db); err != nil {
			return err
		}
	}

	sessions := auth.NewSessions(db)
	token, err := sessions.Create(ctx, user.ID)
	if err != nil {
		return err
	}

	panel := web.NewServer(web.Deps{
		Store:      db,
		Sessions:   sessions,
		ServerName: "servidor-casa",
		Location:   time.Local,
		Containers: containers.New(newEngine(scene), db),
	})

	log.Printf("demonstração em http://%s", address)

	return http.ListenAndServe(address, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "cc_session", Value: token})
		panel.ServeHTTP(w, r)
	}))
}
