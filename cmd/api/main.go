package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"todo-api/internal/api"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := api.OpenDatabase(ctx)
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	defer db.Close()
	if err := api.Migrate(ctx, db); err != nil {
		log.Fatalf("run database migrations: %v", err)
	}

	addr := ":8080"
	if port := os.Getenv("PORT"); port != "" {
		addr = ":" + port
	}
	server := &http.Server{Addr: addr, Handler: api.NewServer(db).Routes(), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("todo API listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}
