package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"
)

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
	`)
	if err != nil {
		return nil, fmt.Errorf("menyiapkan database: %w", err)
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO settings(id, rate_per_kg) VALUES(1, ?)", defaultRatePerKg); err != nil {
		return nil, fmt.Errorf("menyiapkan tarif awal: %w", err)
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
		for _, account := range demoAccounts {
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
