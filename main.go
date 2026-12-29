package main

import (
	"database/sql"
	"embed"
	"log"

	_ "modernc.org/sqlite"
)

//go:embed templates/page.html static/style.css static/app.js
var assets embed.FS

func main() {
	db, err := sql.Open("sqlite", databaseFile)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	app, err := newApp(db)
	if err != nil {
		log.Fatal(err)
	}
	if err := runServer(app); err != nil {
		log.Fatal(err)
	}
}
