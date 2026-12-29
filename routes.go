package main

import (
	"io/fs"
	"log"
	"net/http"
)

func newMux(app *App) (*http.ServeMux, error) {
	staticFiles, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFiles))))
	mux.HandleFunc("GET /login", app.loginPage)
	mux.HandleFunc("POST /login", app.login)
	mux.HandleFunc("GET /register", app.registerPage)
	mux.HandleFunc("POST /register", app.register)
	mux.HandleFunc("POST /logout", app.logout)
	mux.HandleFunc("GET /beranda", app.homePage)
	mux.HandleFunc("GET /", app.dashboard)
	mux.HandleFunc("GET /receipt", app.receipt)
	mux.HandleFunc("POST /orders", app.createOrder)
	mux.HandleFunc("GET /orders/edit", app.editOrderPage)
	mux.HandleFunc("POST /orders/edit", app.editOrder)
	mux.HandleFunc("POST /orders/cancel", app.cancelOrder)
	mux.HandleFunc("POST /orders/status", app.updateStatus)
	mux.HandleFunc("POST /payments", app.createPayment)
	mux.HandleFunc("POST /pickup", app.pickupOrder)
	mux.HandleFunc("POST /settings/rate", app.updateRate)
	return mux, nil
}

func runServer(app *App) error {
	mux, err := newMux(app)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              serverAddress,
		Handler:           mux,
		ReadHeaderTimeout: serverTimeout,
	}
	log.Printf("Laundry Kiloan berjalan di http://%s", serverAddress)
	return server.ListenAndServe()
}
