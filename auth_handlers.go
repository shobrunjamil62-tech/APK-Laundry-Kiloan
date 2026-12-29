package main

import (
	"database/sql"
	"net/http"
	"strings"
)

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
	if user.Role == roleOwner {
		for _, order := range orders {
			if order.Status == statusCancelled {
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
			user.Role = roleCustomer
		}
	} else if err == nil && user.CustomerID != "" {
		user.ID = user.CustomerID
		user.Role = roleCustomer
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
		Name:     sessionCookie,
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

	user := User{ID: id, CustomerID: id, Name: name, Role: roleCustomer}
	a.startSession(w, r, user)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		a.sessions.delete(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
