package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed templates/page.html static/style.css static/app.js
var assets embed.FS

const passwordIterations = 120000

type User struct {
	ID         string
	Name       string
	Role       string
	CustomerID string
}

type Order struct {
	CustomerID   string
	CancelledAt  string
	ID           string
	CustomerName string
	Phone        string
	Weight       float64
	Rate         int64
	Total        int64
	Status       string
	CreatedAt    string
	PaymentID    string
	AmountPaid   int64
	Change       int64
	PaidAt       string
	PickedUpAt   string
}

type PageData struct {
	Page        string
	Title       string
	User        User
	Order       *Order
	Error       string
	Notice      string
	Rate        int64
	Orders      []Order
	Receipt     *Order
	OrderCount  int
	TotalWeight float64
	Revenue     int64
	From        string
	To          string
}

type App struct {
	db        *sql.DB
	templates *template.Template
	sessions  *sessionStore
}

type sessionStore struct {
	mu    sync.RWMutex
	users map[string]User
}

func newSessionStore() *sessionStore {
	return &sessionStore{users: make(map[string]User)}
}

func (s *sessionStore) create(user User) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	s.mu.Lock()
	s.users[token] = user
	s.mu.Unlock()
	return token, nil
}

func (s *sessionStore) get(token string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	user, ok := s.users[token]
	return user, ok
}

func (s *sessionStore) delete(token string) {
	s.mu.Lock()
	delete(s.users, token)
	s.mu.Unlock()
}

func main() {
	db, err := sql.Open("sqlite", "laundry.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	app, err := newApp(db)
	if err != nil {
		log.Fatal(err)
	}

	staticFiles, err := fs.Sub(assets, "static")
	if err != nil {
		log.Fatal(err)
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

	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Println("Laundry Kiloan berjalan di http://localhost:8080")
	log.Fatal(server.ListenAndServe())
}

func newApp(db *sql.DB) (*App, error) {
	_, err := db.Exec(`
		PRAGMA foreign_keys = ON;
		CREATE TABLE IF NOT EXISTS customers (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			phone TEXT NOT NULL UNIQUE,
			username TEXT UNIQUE,
			password_hash TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE IF NOT EXISTS orders (
			id TEXT PRIMARY KEY,
			customer_id TEXT NOT NULL REFERENCES customers(id),
			weight_kg REAL NOT NULL CHECK(weight_kg > 0),
			rate_per_kg INTEGER NOT NULL CHECK(rate_per_kg > 0),
			total INTEGER NOT NULL CHECK(total > 0),
			status TEXT NOT NULL CHECK(status IN ('Diterima', 'Dicuci', 'Selesai')),
			created_at TEXT NOT NULL,
			completed_at TEXT NOT NULL DEFAULT '',
			picked_up_at TEXT NOT NULL DEFAULT '',
			cancelled_at TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE IF NOT EXISTS payments (
			id TEXT PRIMARY KEY,
			order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
			amount INTEGER NOT NULL CHECK(amount > 0),
			change_amount INTEGER NOT NULL CHECK(change_amount >= 0),
			paid_at TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			role TEXT NOT NULL CHECK(role IN ('Kasir', 'Petugas Cuci', 'Pemilik')),
			password_hash TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS settings (
			id INTEGER PRIMARY KEY CHECK(id = 1),
			rate_per_kg INTEGER NOT NULL CHECK(rate_per_kg > 0)
		);
		INSERT OR IGNORE INTO settings(id, rate_per_kg) VALUES(1, 7000);
	`)
	if err != nil {
		return nil, fmt.Errorf("menyiapkan database: %w", err)
	}
	if err := ensureColumn(db, "customers", "username", "TEXT"); err != nil {
		return nil, fmt.Errorf("menyiapkan username pelanggan: %w", err)
	}
	if err := ensureColumn(db, "orders", "cancelled_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return nil, fmt.Errorf("menyiapkan pembatalan order: %w", err)
	}
	if _, err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_customers_username ON customers(username)"); err != nil {
		return nil, fmt.Errorf("menyiapkan indeks username: %w", err)
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return nil, fmt.Errorf("memeriksa akun demo: %w", err)
	}
	if count == 0 {
		for _, account := range []struct {
			username string
			name     string
			role     string
			password string
		}{
			{"kasir", "Kasir Demo", "Kasir", "kasir123"},
			{"cuci", "Petugas Cuci Demo", "Petugas Cuci", "cuci123"},
			{"pemilik", "Pemilik Demo", "Pemilik", "pemilik123"},
		} {
			hash, err := hashPassword(account.password)
			if err != nil {
				return nil, fmt.Errorf("membuat akun demo: %w", err)
			}
			if _, err := db.Exec(
				"INSERT INTO users(username, name, role, password_hash) VALUES(?, ?, ?, ?)",
				account.username, account.name, account.role, hash,
			); err != nil {
				return nil, fmt.Errorf("menyimpan akun demo %s: %w", account.username, err)
			}
		}
	}

	tmpl, err := template.New("page.html").Funcs(template.FuncMap{
		"money": func(amount int64) string {
			return formatRupiah(amount)
		},
		"weight": func(value float64) string {
			return strings.ReplaceAll(strconv.FormatFloat(value, 'f', -1, 64), ".", ",")
		},
		"date": func(value string) string {
			if value == "" {
				return "-"
			}
			t, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return value
			}
			return t.Format("02-01-2006 15:04")
		},
	}).ParseFS(assets, "templates/page.html")
	if err != nil {
		return nil, fmt.Errorf("membaca template: %w", err)
	}

	return &App{db: db, templates: tmpl, sessions: newSessionStore()}, nil
}

func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	user, ok := a.sessionUser(r)
	if !ok {
		a.render(w, PageData{Page: "home", Title: "LaundryKiloan"})
		return
	}
	data := PageData{
		Page:   "dashboard",
		Title:  user.Role,
		User:   user,
		Notice: r.URL.Query().Get("notice"),
		From:   r.URL.Query().Get("from"),
		To:     r.URL.Query().Get("to"),
	}
	if err := a.db.QueryRow("SELECT rate_per_kg FROM settings WHERE id = 1").Scan(&data.Rate); err != nil {
		a.serverError(w, "membaca tarif", err)
		return
	}

	orders, err := a.listOrders(user, data.From, data.To)
	if err != nil {
		a.serverError(w, "membaca daftar order", err)
		return
	}
	data.Orders = orders
	if user.Role == "Pemilik" {
		for _, order := range orders {
			if order.Status == "Batal" {
				continue
			}
			data.OrderCount++
			data.TotalWeight += order.Weight
			if order.PaymentID != "" {
				data.Revenue += order.Total
			}
		}
	}
	a.render(w, data)
}

func (a *App) homePage(w http.ResponseWriter, r *http.Request) {
	user, _ := a.sessionUser(r)
	a.render(w, PageData{Page: "home", Title: "LaundryKiloan", User: user})
}

func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	a.render(w, PageData{Page: "login", Title: "Masuk"})
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.renderError(w, "login", "Formulir tidak dapat dibaca.")
		return
	}
	username := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
	password := r.FormValue("password")

	var user User
	var hash string
	err := a.db.QueryRow(
		"SELECT id, name, role, password_hash FROM users WHERE username = ?",
		username,
	).Scan(&user.ID, &user.Name, &user.Role, &hash)
	if err == sql.ErrNoRows {
		err = a.db.QueryRow(
			"SELECT id, name, password_hash FROM customers WHERE username = ? AND password_hash <> ''",
			username,
		).Scan(&user.CustomerID, &user.Name, &hash)
	}
	if err == sql.ErrNoRows {
		err = a.db.QueryRow(
			"SELECT id, name, password_hash FROM customers WHERE phone = ? AND password_hash <> ''",
			username,
		).Scan(&user.CustomerID, &user.Name, &hash)
		if err == nil {
			user.ID = user.CustomerID
			user.Role = "Pelanggan"
		}
	} else if err == nil && user.CustomerID != "" {
		user.ID = user.CustomerID
		user.Role = "Pelanggan"
	}
	if err != nil || !verifyPassword(password, hash) {
		a.renderError(w, "login", "Username/nomor telepon atau kata sandi salah.")
		return
	}

	token, err := a.sessions.create(user)
	if err != nil {
		a.serverError(w, "membuat sesi login", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "laundry_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) registerPage(w http.ResponseWriter, r *http.Request) {
	a.render(w, PageData{Page: "register", Title: "Daftar Akun"})
}

func (a *App) register(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.renderError(w, "register", "Formulir tidak dapat dibaca.")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	username := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
	phone := strings.TrimSpace(r.FormValue("phone"))
	password := r.FormValue("password")
	if name == "" || !validUsername(username) || phone == "" || len(password) < 8 {
		a.renderError(w, "register", "Isi nama, username (3–24 huruf, angka, titik, garis bawah, atau tanda hubung), nomor HP, dan kata sandi minimal 8 karakter.")
		return
	}
	hash, err := hashPassword(password)
	if err != nil {
		a.serverError(w, "mengamankan kata sandi", err)
		return
	}

	tx, err := a.db.Begin()
	if err != nil {
		a.serverError(w, "memulai pendaftaran", err)
		return
	}
	defer tx.Rollback()

	var id, existingHash string
	err = tx.QueryRow("SELECT id, password_hash FROM customers WHERE phone = ?", phone).Scan(&id, &existingHash)
	if err != nil && err != sql.ErrNoRows {
		a.serverError(w, "memeriksa akun pelanggan", err)
		return
	}
	var staffUsername string
	staffErr := tx.QueryRow("SELECT username FROM users WHERE lower(username) = ?", username).Scan(&staffUsername)
	if staffErr == nil {
		a.renderError(w, "register", "Username ini sudah digunakan. Silakan pilih username lain.")
		return
	}
	if staffErr != sql.ErrNoRows {
		a.serverError(w, "memeriksa username petugas", staffErr)
		return
	}
	var usernameOwner string
	usernameErr := tx.QueryRow("SELECT id FROM customers WHERE username = ?", username).Scan(&usernameOwner)
	if usernameErr != nil && usernameErr != sql.ErrNoRows {
		a.serverError(w, "memeriksa username pelanggan", usernameErr)
		return
	}
	if usernameErr == nil && (err == sql.ErrNoRows || usernameOwner != id) {
		a.renderError(w, "register", "Username ini sudah digunakan. Silakan pilih username lain.")
		return
	}
	if err == sql.ErrNoRows {
		id, err = nextCustomerID(tx)
		if err == nil {
			_, err = tx.Exec(
				"INSERT INTO customers(id, name, phone, username, password_hash) VALUES(?, ?, ?, ?, ?)",
				id, name, phone, username, hash,
			)
		}
	} else if err == nil && existingHash == "" {
		_, err = tx.Exec("UPDATE customers SET name = ?, username = ?, password_hash = ? WHERE id = ?", name, username, hash, id)
	} else if err == nil {
		a.renderError(w, "register", "Nomor HP ini sudah memiliki akun. Silakan masuk.")
		return
	}
	if err != nil {
		if isUniqueViolation(err) {
			a.renderError(w, "register", "Nomor HP atau username sudah digunakan akun lain.")
			return
		}
		a.serverError(w, "menyimpan pendaftaran", err)
		return
	}
	if err := tx.Commit(); err != nil {
		a.serverError(w, "menyelesaikan pendaftaran", err)
		return
	}

	user := User{ID: id, CustomerID: id, Name: name, Role: "Pelanggan"}
	a.startSession(w, r, user)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("laundry_session"); err == nil {
		a.sessions.delete(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "laundry_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *App) receipt(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if user.Role != "Kasir" && user.Role != "Pemilik" && user.Role != "Pelanggan" {
		http.Error(w, "Anda tidak memiliki izin untuk melihat nota.", http.StatusForbidden)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	query := `
		SELECT o.customer_id, o.id, c.name, c.phone, o.weight_kg, o.rate_per_kg,
		       o.total, CASE WHEN o.cancelled_at <> '' THEN 'Batal' ELSE o.status END,
		       o.created_at, o.cancelled_at, COALESCE(p.id, ''), COALESCE(p.amount, 0),
		       COALESCE(p.change_amount, 0), COALESCE(p.paid_at, ''), o.picked_up_at
		FROM orders o
		JOIN customers c ON c.id = o.customer_id
		LEFT JOIN payments p ON p.order_id = o.id
		WHERE o.id = ?`
	args := []any{id}
	if user.Role == "Pelanggan" {
		query += " AND o.customer_id = ?"
		args = append(args, user.CustomerID)
	}
	var order Order
	err := a.db.QueryRow(query, args...).Scan(
		&order.CustomerID, &order.ID, &order.CustomerName, &order.Phone, &order.Weight,
		&order.Rate, &order.Total, &order.Status, &order.CreatedAt, &order.CancelledAt, &order.PaymentID,
		&order.AmountPaid, &order.Change, &order.PaidAt, &order.PickedUpAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "membaca nota", err)
		return
	}
	a.render(w, PageData{Page: "receipt", Title: "Nota " + order.ID, User: user, Receipt: &order})
}

func (a *App) createOrder(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireRoles(w, r, "Kasir")
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Form order tidak dapat dibaca.")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	kg, err := parseWeight(r.FormValue("weight"))
	if name == "" || phone == "" || err != nil {
		a.redirectNotice(w, r, "Isi nama, nomor HP, dan berat yang lebih dari 0 kg.")
		return
	}

	tx, err := a.db.Begin()
	if err != nil {
		a.serverError(w, "memulai order", err)
		return
	}
	defer tx.Rollback()

	var customerID string
	err = tx.QueryRow("SELECT id FROM customers WHERE phone = ?", phone).Scan(&customerID)
	if err == sql.ErrNoRows {
		customerID, err = nextCustomerID(tx)
		if err == nil {
			_, err = tx.Exec(
				"INSERT INTO customers(id, name, phone) VALUES(?, ?, ?)",
				customerID, name, phone,
			)
		}
	} else if err == nil {
		_, err = tx.Exec("UPDATE customers SET name = ? WHERE id = ?", name, customerID)
	}
	if err != nil {
		a.serverError(w, "menyimpan data pelanggan", err)
		return
	}

	var rate int64
	if err := tx.QueryRow("SELECT rate_per_kg FROM settings WHERE id = 1").Scan(&rate); err != nil {
		a.serverError(w, "membaca tarif", err)
		return
	}
	total, err := calculateTotal(kg, rate)
	if err != nil {
		a.redirectNotice(w, r, err.Error())
		return
	}
	orderID, err := nextDailyID(tx, "orders", "ORD")
	if err != nil {
		a.serverError(w, "membuat nomor order", err)
		return
	}
	_, err = tx.Exec(
		"INSERT INTO orders(id, customer_id, weight_kg, rate_per_kg, total, status, created_at) VALUES(?, ?, ?, ?, ?, 'Diterima', ?)",
		orderID, customerID, kg, rate, total, time.Now().Format(time.RFC3339),
	)
	if err != nil {
		a.serverError(w, "menyimpan order", err)
		return
	}
	if err := tx.Commit(); err != nil {
		a.serverError(w, "menyelesaikan order", err)
		return
	}
	http.Redirect(w, r, "/receipt?id="+url.QueryEscape(orderID), http.StatusSeeOther)
}

func (a *App) editOrderPage(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireRoles(w, r, "Kasir")
	if !ok {
		return
	}
	order, err := a.loadOrder(strings.TrimSpace(r.URL.Query().Get("id")))
	if errors.Is(err, sql.ErrNoRows) {
		a.redirectNotice(w, r, "Order tidak ditemukan.")
		return
	}
	if err != nil {
		a.serverError(w, "membaca order untuk diedit", err)
		return
	}
	if !canEditOrder(order) {
		a.redirectNotice(w, r, "Order hanya dapat diedit sebelum dibayar, diambil, atau dibatalkan.")
		return
	}
	a.render(w, PageData{Page: "edit", Title: "Edit Order", User: user, Order: &order})
}

func (a *App) editOrder(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireRoles(w, r, "Kasir"); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Form edit order tidak dapat dibaca.")
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	name := strings.TrimSpace(r.FormValue("name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	weight, err := parseWeight(r.FormValue("weight"))
	if name == "" || phone == "" || err != nil {
		a.redirectNotice(w, r, "Isi nama, nomor HP, dan berat yang lebih dari 0 kg.")
		return
	}

	tx, err := a.db.Begin()
	if err != nil {
		a.serverError(w, "memulai edit order", err)
		return
	}
	defer tx.Rollback()

	var customerID, status, cancelledAt, paymentID string
	var rate int64
	err = tx.QueryRow(`
		SELECT o.customer_id, o.status, o.cancelled_at, o.rate_per_kg, COALESCE(p.id, '')
		FROM orders o LEFT JOIN payments p ON p.order_id = o.id WHERE o.id = ?`,
		id,
	).Scan(&customerID, &status, &cancelledAt, &rate, &paymentID)
	if errors.Is(err, sql.ErrNoRows) {
		a.redirectNotice(w, r, "Order tidak ditemukan.")
		return
	}
	if err != nil {
		a.serverError(w, "memeriksa kelayakan edit order", err)
		return
	}
	if (status != "Diterima" && status != "Dicuci" && status != "Selesai") ||
		cancelledAt != "" || paymentID != "" {
		a.redirectNotice(w, r, "Order hanya dapat diedit sebelum dibayar, diambil, atau dibatalkan.")
		return
	}

	var otherCustomer string
	err = tx.QueryRow("SELECT id FROM customers WHERE phone = ? AND id <> ?", phone, customerID).Scan(&otherCustomer)
	if err == nil {
		a.redirectNotice(w, r, "Nomor HP tersebut sudah terhubung ke pelanggan lain.")
		return
	}
	if err != nil && err != sql.ErrNoRows {
		a.serverError(w, "memeriksa nomor HP pelanggan", err)
		return
	}

	total, err := calculateTotal(weight, rate)
	if err != nil {
		a.redirectNotice(w, r, err.Error())
		return
	}
	if _, err := tx.Exec("UPDATE customers SET name = ?, phone = ? WHERE id = ?", name, phone, customerID); err != nil {
		a.serverError(w, "memperbarui data pelanggan", err)
		return
	}
	result, err := tx.Exec(`
		UPDATE orders SET weight_kg = ?, total = ?
		WHERE id = ? AND status IN ('Diterima', 'Dicuci', 'Selesai') AND cancelled_at = ''
		AND NOT EXISTS (SELECT 1 FROM payments WHERE payments.order_id = orders.id)`,
		weight, total, id,
	)
	if err != nil {
		a.serverError(w, "memperbarui order", err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		a.serverError(w, "memeriksa perubahan order", err)
		return
	}
	if changed != 1 {
		a.redirectNotice(w, r, "Order sudah berubah dan tidak dapat diedit. Muat ulang halaman.")
		return
	}
	if err := tx.Commit(); err != nil {
		a.serverError(w, "menyimpan perubahan order", err)
		return
	}
	a.redirectNotice(w, r, "Order "+id+" berhasil diperbarui.")
}

func (a *App) cancelOrder(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireRoles(w, r, "Kasir"); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Permintaan pembatalan order tidak dapat dibaca.")
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	result, err := a.db.Exec(`
		UPDATE orders SET cancelled_at = ?
		WHERE id = ? AND cancelled_at = '' AND picked_up_at = ''
		AND NOT EXISTS (SELECT 1 FROM payments WHERE payments.order_id = orders.id)`,
		time.Now().Format(time.RFC3339), id,
	)
	if err != nil {
		a.serverError(w, "membatalkan order", err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		a.serverError(w, "memeriksa pembatalan order", err)
		return
	}
	if changed != 1 {
		a.redirectNotice(w, r, "Order tidak ditemukan atau sudah dibayar, diambil, atau dibatalkan.")
		return
	}
	a.redirectNotice(w, r, "Order "+id+" dibatalkan. Riwayat tetap tersimpan.")
}

func (a *App) updateStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireRoles(w, r, "Petugas Cuci"); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Form status tidak dapat dibaca.")
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	next := strings.TrimSpace(r.FormValue("status"))
	var current, cancelledAt string
	if err := a.db.QueryRow("SELECT status, cancelled_at FROM orders WHERE id = ?", id).Scan(&current, &cancelledAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			a.redirectNotice(w, r, "Order tidak ditemukan.")
			return
		}
		a.serverError(w, "membaca status order", err)
		return
	}
	if cancelledAt != "" {
		a.redirectNotice(w, r, "Order yang dibatalkan tidak dapat diproses.")
		return
	}
	if !canTransition(current, next) {
		a.redirectNotice(w, r, "Perubahan status tidak valid.")
		return
	}
	completed := ""
	if next == "Selesai" {
		completed = time.Now().Format(time.RFC3339)
	}
	result, err := a.db.Exec(
		"UPDATE orders SET status = ?, completed_at = CASE WHEN ? = '' THEN completed_at ELSE ? END WHERE id = ? AND status = ? AND cancelled_at = ''",
		next, completed, completed, id, current,
	)
	if err != nil {
		a.serverError(w, "memperbarui status order", err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		a.serverError(w, "memeriksa pembaruan status order", err)
		return
	}
	if changed != 1 {
		a.redirectNotice(w, r, "Status order berubah. Muat ulang halaman dan coba lagi.")
		return
	}
	a.redirectNotice(w, r, "Status order "+id+" diperbarui menjadi "+next+".")
}

func (a *App) createPayment(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireRoles(w, r, "Kasir"); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Form pembayaran tidak dapat dibaca.")
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	amount, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("amount")), 10, 64)
	if err != nil || amount <= 0 {
		a.redirectNotice(w, r, "Jumlah pembayaran harus berupa angka lebih dari 0.")
		return
	}

	tx, err := a.db.Begin()
	if err != nil {
		a.serverError(w, "memulai pembayaran", err)
		return
	}
	defer tx.Rollback()
	var total int64
	var status, cancelledAt string
	err = tx.QueryRow("SELECT total, status, cancelled_at FROM orders WHERE id = ?", id).Scan(&total, &status, &cancelledAt)
	if errors.Is(err, sql.ErrNoRows) {
		a.redirectNotice(w, r, "Order tidak ditemukan.")
		return
	}
	if err != nil {
		a.serverError(w, "membaca order untuk pembayaran", err)
		return
	}
	if cancelledAt != "" {
		a.redirectNotice(w, r, "Order yang dibatalkan tidak dapat dibayar.")
		return
	}
	if status != "Selesai" {
		a.redirectNotice(w, r, "Pembayaran hanya dapat dicatat setelah cucian selesai.")
		return
	}
	if amount < total {
		a.redirectNotice(w, r, "Jumlah bayar kurang dari total biaya.")
		return
	}
	paymentID, err := nextDailyID(tx, "payments", "BYR")
	if err != nil {
		a.serverError(w, "membuat nomor pembayaran", err)
		return
	}
	_, err = tx.Exec(
		"INSERT INTO payments(id, order_id, amount, change_amount, paid_at) VALUES(?, ?, ?, ?, ?)",
		paymentID, id, amount, amount-total, time.Now().Format(time.RFC3339),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			a.redirectNotice(w, r, "Pembayaran untuk order ini sudah tercatat.")
			return
		}
		a.serverError(w, "menyimpan pembayaran", err)
		return
	}
	if err := tx.Commit(); err != nil {
		a.serverError(w, "menyelesaikan pembayaran", err)
		return
	}
	a.redirectNotice(w, r, "Pembayaran "+paymentID+" berhasil dicatat.")
}

func (a *App) pickupOrder(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireRoles(w, r, "Kasir"); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Form pengambilan tidak dapat dibaca.")
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	result, err := a.db.Exec(`
		UPDATE orders SET picked_up_at = ?
		WHERE id = ? AND status = 'Selesai' AND picked_up_at = '' AND cancelled_at = ''
		AND EXISTS (SELECT 1 FROM payments WHERE payments.order_id = orders.id)`,
		time.Now().Format(time.RFC3339), id,
	)
	if err != nil {
		a.serverError(w, "mencatat pengambilan cucian", err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		a.serverError(w, "memeriksa pengambilan cucian", err)
		return
	}
	if changed != 1 {
		a.redirectNotice(w, r, "Cucian harus selesai dan sudah dibayar sebelum diserahkan.")
		return
	}
	a.redirectNotice(w, r, "Pengambilan order "+id+" berhasil dicatat.")
}

func (a *App) updateRate(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireRoles(w, r, "Pemilik"); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.redirectNotice(w, r, "Form tarif tidak dapat dibaca.")
		return
	}
	rate, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("rate")), 10, 64)
	if err != nil || rate <= 0 {
		a.redirectNotice(w, r, "Tarif harus berupa angka lebih dari 0.")
		return
	}
	if _, err := a.db.Exec("UPDATE settings SET rate_per_kg = ? WHERE id = 1", rate); err != nil {
		a.serverError(w, "memperbarui tarif", err)
		return
	}
	a.redirectNotice(w, r, "Tarif per kilogram berhasil diperbarui.")
}

func (a *App) listOrders(user User, from, to string) ([]Order, error) {
	query := `
		SELECT o.customer_id, o.id, c.name, c.phone, o.weight_kg, o.rate_per_kg, o.total,
		       CASE WHEN o.cancelled_at <> '' THEN 'Batal' ELSE o.status END,
		       o.created_at, o.cancelled_at, COALESCE(p.id, ''), COALESCE(p.amount, 0),
		       COALESCE(p.change_amount, 0), COALESCE(p.paid_at, ''), o.picked_up_at
		FROM orders o
		JOIN customers c ON c.id = o.customer_id
		LEFT JOIN payments p ON p.order_id = o.id`
	args := []any{}
	conditions := []string{}
	if user.Role == "Pelanggan" {
		conditions = append(conditions, "o.customer_id = ?")
		args = append(args, user.CustomerID)
	} else if user.Role == "Kasir" || user.Role == "Pemilik" {
		if from != "" {
			conditions = append(conditions, "substr(o.created_at, 1, 10) >= ?")
			args = append(args, from)
		}
		if to != "" {
			conditions = append(conditions, "substr(o.created_at, 1, 10) <= ?")
			args = append(args, to)
		}
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY o.created_at DESC, o.id DESC"

	rows, err := a.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var orders []Order
	for rows.Next() {
		var order Order
		if err := rows.Scan(
			&order.CustomerID, &order.ID, &order.CustomerName, &order.Phone, &order.Weight, &order.Rate,
			&order.Total, &order.Status, &order.CreatedAt, &order.CancelledAt, &order.PaymentID,
			&order.AmountPaid, &order.Change, &order.PaidAt, &order.PickedUpAt,
		); err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

func (a *App) loadOrder(id string) (Order, error) {
	var order Order
	err := a.db.QueryRow(`
		SELECT o.customer_id, o.id, c.name, c.phone, o.weight_kg, o.rate_per_kg, o.total,
		       CASE WHEN o.cancelled_at <> '' THEN 'Batal' ELSE o.status END,
		       o.created_at, o.cancelled_at, COALESCE(p.id, ''), COALESCE(p.amount, 0),
		       COALESCE(p.change_amount, 0), COALESCE(p.paid_at, ''), o.picked_up_at
		FROM orders o
		JOIN customers c ON c.id = o.customer_id
		LEFT JOIN payments p ON p.order_id = o.id
		WHERE o.id = ?`, id,
	).Scan(
		&order.CustomerID, &order.ID, &order.CustomerName, &order.Phone, &order.Weight,
		&order.Rate, &order.Total, &order.Status, &order.CreatedAt, &order.CancelledAt,
		&order.PaymentID, &order.AmountPaid, &order.Change, &order.PaidAt, &order.PickedUpAt,
	)
	return order, err
}

func ensureColumn(db *sql.DB, table, column, definition string) error {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + definition)
	return err
}

func validUsername(username string) bool {
	if len(username) < 3 || len(username) > 24 {
		return false
	}
	for _, char := range username {
		if (char < 'a' || char > 'z') &&
			(char < '0' || char > '9') &&
			char != '.' && char != '_' && char != '-' {
			return false
		}
	}
	return true
}

func canEditOrder(order Order) bool {
	return (order.Status == "Diterima" || order.Status == "Dicuci" || order.Status == "Selesai") &&
		order.CancelledAt == "" &&
		order.PaymentID == "" && order.PickedUpAt == ""
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}

func (a *App) requireUser(w http.ResponseWriter, r *http.Request) (User, bool) {
	user, ok := a.sessionUser(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return User{}, false
	}
	return user, true
}

func (a *App) sessionUser(r *http.Request) (User, bool) {
	cookie, err := r.Cookie("laundry_session")
	if err != nil {
		return User{}, false
	}
	user, ok := a.sessions.get(cookie.Value)
	if !ok {
		return User{}, false
	}
	return user, true
}

func (a *App) requireRoles(w http.ResponseWriter, r *http.Request, allowed ...string) (User, bool) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return User{}, false
	}
	for _, role := range allowed {
		if user.Role == role {
			return user, true
		}
	}
	http.Error(w, "Anda tidak memiliki izin untuk melakukan tindakan ini.", http.StatusForbidden)
	return User{}, false
}

func (a *App) startSession(w http.ResponseWriter, r *http.Request, user User) {
	token, err := a.sessions.create(user)
	if err != nil {
		a.serverError(w, "membuat sesi", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "laundry_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) render(w http.ResponseWriter, data PageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.templates.ExecuteTemplate(w, "page.html", data); err != nil {
		log.Printf("merender halaman: %v", err)
		http.Error(w, "Halaman tidak dapat ditampilkan.", http.StatusInternalServerError)
	}
}

func (a *App) renderError(w http.ResponseWriter, page, message string) {
	a.render(w, PageData{Page: page, Title: "Laundry Kiloan", Error: message})
}

func (a *App) serverError(w http.ResponseWriter, operation string, err error) {
	log.Printf("%s: %v", operation, err)
	http.Error(w, "Terjadi kesalahan saat memproses data. Periksa terminal VS Code.", http.StatusInternalServerError)
}

func (a *App) redirectNotice(w http.ResponseWriter, r *http.Request, notice string) {
	http.Redirect(w, r, "/?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func nextCustomerID(tx *sql.Tx) (string, error) {
	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM customers").Scan(&count); err != nil {
		return "", err
	}
	return fmt.Sprintf("PLG-%04d", count+1), nil
}

func nextDailyID(tx *sql.Tx, table, prefix string) (string, error) {
	if table != "orders" && table != "payments" {
		return "", fmt.Errorf("jenis nomor tidak didukung: %s", table)
	}
	today := time.Now().Format("060102")
	var count int
	query := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE substr(id, 5, 6) = ?", table)
	if err := tx.QueryRow(query, today).Scan(&count); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%s-%03d", prefix, today, count+1), nil
}

func parseWeight(value string) (float64, error) {
	weight, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(value), ",", "."), 64)
	if err != nil || math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 {
		return 0, errors.New("berat harus berupa angka lebih dari 0")
	}
	return weight, nil
}

func calculateTotal(weight float64, rate int64) (int64, error) {
	if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) || rate <= 0 {
		return 0, errors.New("Berat dan tarif harus lebih dari 0.")
	}
	total := math.Round(weight * float64(rate))
	if total > float64(math.MaxInt64) {
		return 0, errors.New("Total biaya terlalu besar.")
	}
	return int64(total), nil
}

func canTransition(current, next string) bool {
	return (current == "Diterima" && next == "Dicuci") ||
		(current == "Dicuci" && next == "Selesai")
}

func formatRupiah(amount int64) string {
	digits := strconv.FormatInt(amount, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "." + digits[i:]
	}
	return "Rp " + digits
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	digest := derivePassword(password, salt)
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(digest), nil
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 2 {
		return false
	}
	salt, err := hex.DecodeString(parts[0])
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	actual := derivePassword(password, salt)
	return hmac.Equal(actual, expected)
}

func derivePassword(password string, salt []byte) []byte {
	mac := hmac.New(sha256.New, []byte(password))
	_, _ = mac.Write(salt)
	_, _ = mac.Write([]byte{0, 0, 0, 1})
	u := mac.Sum(nil)
	result := append([]byte(nil), u...)
	for i := 1; i < passwordIterations; i++ {
		mac = hmac.New(sha256.New, []byte(password))
		_, _ = mac.Write(u)
		u = mac.Sum(nil)
		for j := range result {
			result[j] ^= u[j]
		}
	}
	return result
}
