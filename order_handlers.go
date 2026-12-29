package main

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (a *App) receipt(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if user.Role != roleCashier && user.Role != roleOwner && user.Role != roleCustomer {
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
	if user.Role == roleCustomer {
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
	_, ok := a.requireRoles(w, r, roleCashier)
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
	user, ok := a.requireRoles(w, r, roleCashier)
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
	if _, ok := a.requireRoles(w, r, roleCashier); !ok {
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

	var customerID, status, cancelledAt, pickedUpAt, paymentID string
	var rate int64
	err = tx.QueryRow(`
		SELECT o.customer_id, o.status, o.cancelled_at, o.picked_up_at, o.rate_per_kg, COALESCE(p.id, '')
		FROM orders o LEFT JOIN payments p ON p.order_id = o.id WHERE o.id = ?`,
		id,
	).Scan(&customerID, &status, &cancelledAt, &pickedUpAt, &rate, &paymentID)
	if errors.Is(err, sql.ErrNoRows) {
		a.redirectNotice(w, r, "Order tidak ditemukan.")
		return
	}
	if err != nil {
		a.serverError(w, "memeriksa kelayakan edit order", err)
		return
	}
	if (status != statusReceived && status != statusWashing && status != statusDone) ||
		cancelledAt != "" || pickedUpAt != "" || paymentID != "" {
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
		WHERE id = ? AND status IN ('Diterima', 'Dicuci', 'Selesai') AND cancelled_at = '' AND picked_up_at = ''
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
	if _, ok := a.requireRoles(w, r, roleCashier); !ok {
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
	if _, ok := a.requireRoles(w, r, roleWasher); !ok {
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
	if next == statusDone {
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
	if _, ok := a.requireRoles(w, r, roleCashier); !ok {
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
	if status != statusDone {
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
	if _, ok := a.requireRoles(w, r, roleCashier); !ok {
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
	if _, ok := a.requireRoles(w, r, roleOwner); !ok {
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
