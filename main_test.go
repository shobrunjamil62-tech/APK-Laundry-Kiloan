package main

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestParseWeight(t *testing.T) {
	tests := []struct {
		input string
		want  float64
		ok    bool
	}{
		{"3,5", 3.5, true},
		{"2", 2, true},
		{"0", 0, false},
		{"tebal", 0, false},
	}
	for _, test := range tests {
		got, err := parseWeight(test.input)
		if (err == nil) != test.ok {
			t.Fatalf("parseWeight(%q) error = %v, want success %v", test.input, err, test.ok)
		}
		if test.ok && got != test.want {
			t.Errorf("parseWeight(%q) = %v, want %v", test.input, got, test.want)
		}
	}
}

func TestCalculateTotal(t *testing.T) {
	got, err := calculateTotal(3.5, 7000)
	if err != nil {
		t.Fatal(err)
	}
	if got != 24500 {
		t.Fatalf("calculateTotal(3.5, 7000) = %d, want 24500", got)
	}
	if _, err := calculateTotal(0, 7000); err == nil {
		t.Fatal("expected invalid weight to be rejected")
	}
}

func TestCanTransition(t *testing.T) {
	for _, test := range []struct {
		current string
		next    string
		want    bool
	}{
		{"Diterima", "Dicuci", true},
		{"Dicuci", "Selesai", true},
		{"Diterima", "Selesai", false},
		{"Selesai", "Dicuci", false},
	} {
		if got := canTransition(test.current, test.next); got != test.want {
			t.Errorf("canTransition(%q, %q) = %v, want %v", test.current, test.next, got, test.want)
		}
	}
}

func TestCanEditOrder(t *testing.T) {
	if !canEditOrder(Order{Status: "Selesai"}) {
		t.Fatal("a completed but unpaid and unpicked order should remain editable")
	}
	if canEditOrder(Order{Status: "Selesai", PaymentID: "BYR-TEST"}) {
		t.Fatal("a paid order must not remain editable")
	}
	if canEditOrder(Order{Status: "Selesai", PickedUpAt: "2026-11-16T10:00:00Z"}) {
		t.Fatal("a picked-up order must not remain editable")
	}
}

func TestPasswordHash(t *testing.T) {
	hash, err := hashPassword("contohsandi")
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPassword("contohsandi", hash) {
		t.Fatal("password hash did not verify")
	}
	if verifyPassword("salah", hash) {
		t.Fatal("incorrect password verified")
	}
}

func TestCashierPaymentFormPrefillsVisibleAmount(t *testing.T) {
	app := newTestApp(t)
	var page bytes.Buffer
	err := app.templates.ExecuteTemplate(&page, "page.html", PageData{
		Page:  "dashboard",
		Title: "Kasir",
		User:  User{ID: "kasir", Role: "Kasir"},
		From:  "2026-11-15",
		To:    "2026-11-16",
		Orders: []Order{{
			ID: "ORD-TEST", CustomerName: "Pelanggan Uji", Phone: "081234567890",
			Weight: 2, Rate: 7000, Total: 14000, Status: "Selesai",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	html := page.String()
	if !strings.Contains(html, `<label>Bayar (Rp)<input name="amount" type="number" min="14000" value="14000"`) {
		t.Fatal("payment form should show the amount input prefilled with the order total")
	}
	if strings.Contains(html, `class="sr-only"`) {
		t.Fatal("payment amount input must not be hidden")
	}
	if !strings.Contains(html, `name="from" value="2026-11-15"`) ||
		!strings.Contains(html, `name="to" value="2026-11-16"`) {
		t.Fatal("cashier order table should expose the selected date range")
	}
	if !strings.Contains(html, `>Edit</a>`) || !strings.Contains(html, `>Batalkan</button>`) {
		t.Fatal("cashier should see Edit and Batalkan for a completed unpaid order")
	}
}

func TestWasherCannotSeeReceiptLink(t *testing.T) {
	app := newTestApp(t)
	var page bytes.Buffer
	err := app.templates.ExecuteTemplate(&page, "page.html", PageData{
		Page:  "dashboard",
		Title: "Petugas Cuci",
		User:  User{ID: "cuci", Role: "Petugas Cuci"},
		Orders: []Order{{
			ID: "ORD-TEST", CustomerName: "Pelanggan Uji", Phone: "081234567890",
			Weight: 2, Rate: 7000, Total: 14000, Status: "Diterima",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.String(), `href="/receipt?id=ORD-TEST"`) {
		t.Fatal("washer dashboard must not expose a receipt link")
	}
}

func TestRegisterAndLoginWithUsernameOrPhone(t *testing.T) {
	app := newTestApp(t)
	register := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(url.Values{
		"name": {"Dewi Uji"}, "username": {"dewi_uji"}, "phone": {"081234567801"}, "password": {"rahasia123"},
	}.Encode()))
	register.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	registerResponse := httptest.NewRecorder()
	app.register(registerResponse, register)
	if registerResponse.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d, want %d", registerResponse.Code, http.StatusSeeOther)
	}

	for _, identifier := range []string{"dewi_uji", "081234567801"} {
		login := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{
			"username": {identifier}, "password": {"rahasia123"},
		}.Encode()))
		login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		app.login(response, login)
		if response.Code != http.StatusSeeOther {
			t.Errorf("login with %q returned status %d, want %d", identifier, response.Code, http.StatusSeeOther)
		}
	}
}

func TestPublicHomeAndAccountNavigation(t *testing.T) {
	app := newTestApp(t)
	response := httptest.NewRecorder()
	app.homePage(response, httptest.NewRequest(http.MethodGet, "/beranda", nil))
	html := response.Body.String()
	for _, expected := range []string{
		"data-menu-toggle", "id=\"site-menu\"", "href=\"/login\"", "href=\"/register\"",
		"Perawatan pakaian", "id=\"alur\"",
	} {
		if !strings.Contains(html, expected) {
			t.Errorf("home page is missing %q", expected)
		}
	}
	if strings.Contains(html, "Prototipe lokal") {
		t.Fatal("public navigation should not show the prototype badge")
	}
	user := User{ID: "kasir", Role: "Kasir"}
	token, err := app.sessions.create(user)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/beranda", nil)
	request.AddCookie(&http.Cookie{Name: "laundry_session", Value: token})
	response = httptest.NewRecorder()
	app.homePage(response, request)
	html = response.Body.String()
	if !strings.Contains(html, `class="user-label">Kasir</span>`) ||
		!strings.Contains(html, `action="/logout"`) ||
		!strings.Contains(html, `href="/">Dashboard</a>`) {
		t.Fatal("authenticated home page should retain its role and dashboard/logout menu")
	}

	response = httptest.NewRecorder()
	app.registerPage(response, httptest.NewRequest(http.MethodGet, "/register", nil))
	html = response.Body.String()
	for _, expected := range []string{"name=\"username\"", "data-password-toggle", "type=\"password\"", "/static/app.js"} {
		if !strings.Contains(html, expected) {
			t.Errorf("registration page is missing %q", expected)
		}
	}
}

func TestCashierEditAndCancelSyncToWasherHistory(t *testing.T) {
	app := newTestApp(t)
	now := "2026-11-16T00:30:00+07:00"
	if _, err := app.db.Exec(
		"INSERT INTO customers(id, name, phone) VALUES('PLG-TEST', 'Nama Lama', '081234567802')",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := app.db.Exec(`
		INSERT INTO orders(id, customer_id, weight_kg, rate_per_kg, total, status, created_at)
		VALUES('ORD-TEST', 'PLG-TEST', 2, 7000, 14000, 'Diterima', ?)`, now,
	); err != nil {
		t.Fatal(err)
	}
	token, err := app.sessions.create(User{ID: "kasir", Role: "Kasir"})
	if err != nil {
		t.Fatal(err)
	}

	edit := httptest.NewRequest(http.MethodPost, "/orders/edit", strings.NewReader(url.Values{
		"id": {"ORD-TEST"}, "name": {"Nama Baru"}, "phone": {"081234567803"}, "weight": {"3"},
	}.Encode()))
	edit.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	edit.AddCookie(&http.Cookie{Name: "laundry_session", Value: token})
	editResponse := httptest.NewRecorder()
	app.editOrder(editResponse, edit)
	if editResponse.Code != http.StatusSeeOther {
		t.Fatalf("edit status = %d, want %d", editResponse.Code, http.StatusSeeOther)
	}

	washerOrders, err := app.listOrders(User{Role: "Petugas Cuci"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(washerOrders) != 1 || washerOrders[0].CustomerName != "Nama Baru" ||
		washerOrders[0].Weight != 3 || washerOrders[0].Total != 21000 {
		t.Fatalf("washer did not see edited order data: %+v", washerOrders)
	}
	todayOrders, err := app.listOrders(User{Role: "Kasir"}, "2026-11-16", "2026-11-16")
	if err != nil {
		t.Fatal(err)
	}
	if len(todayOrders) != 1 {
		t.Fatalf("today's order filter returned %d orders, want 1", len(todayOrders))
	}

	washerToken, err := app.sessions.create(User{ID: "cuci", Role: "Petugas Cuci"})
	if err != nil {
		t.Fatal(err)
	}
	update := httptest.NewRequest(http.MethodPost, "/orders/status", strings.NewReader(url.Values{
		"id": {"ORD-TEST"}, "status": {"Dicuci"},
	}.Encode()))
	update.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	update.AddCookie(&http.Cookie{Name: "laundry_session", Value: washerToken})
	app.updateStatus(httptest.NewRecorder(), update)

	edit = httptest.NewRequest(http.MethodPost, "/orders/edit", strings.NewReader(url.Values{
		"id": {"ORD-TEST"}, "name": {"Nama Terkoreksi"}, "phone": {"081234567803"}, "weight": {"4"},
	}.Encode()))
	edit.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	edit.AddCookie(&http.Cookie{Name: "laundry_session", Value: token})
	editResponse = httptest.NewRecorder()
	app.editOrder(editResponse, edit)
	if editResponse.Code != http.StatusSeeOther {
		t.Fatalf("edit after washing started status = %d, want %d", editResponse.Code, http.StatusSeeOther)
	}
	washerOrders, err = app.listOrders(User{Role: "Petugas Cuci"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(washerOrders) != 1 || washerOrders[0].Status != "Dicuci" ||
		washerOrders[0].CustomerName != "Nama Terkoreksi" ||
		washerOrders[0].Weight != 4 || washerOrders[0].Total != 28000 {
		t.Fatalf("washer did not see corrected in-progress order: %+v", washerOrders)
	}

	cancel := httptest.NewRequest(http.MethodPost, "/orders/cancel", strings.NewReader(url.Values{"id": {"ORD-TEST"}}.Encode()))
	cancel.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cancel.AddCookie(&http.Cookie{Name: "laundry_session", Value: token})
	cancelResponse := httptest.NewRecorder()
	app.cancelOrder(cancelResponse, cancel)
	if cancelResponse.Code != http.StatusSeeOther {
		t.Fatalf("cancel status = %d, want %d", cancelResponse.Code, http.StatusSeeOther)
	}

	washerOrders, err = app.listOrders(User{Role: "Petugas Cuci"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(washerOrders) != 1 || washerOrders[0].Status != "Batal" {
		t.Fatalf("cancelled order history was not synchronized: %+v", washerOrders)
	}
	var count int
	if err := app.db.QueryRow("SELECT COUNT(*) FROM orders WHERE id = 'ORD-TEST'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("cancellation should retain the order history")
	}
	update = httptest.NewRequest(http.MethodPost, "/orders/status", strings.NewReader(url.Values{
		"id": {"ORD-TEST"}, "status": {"Selesai"},
	}.Encode()))
	update.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	update.AddCookie(&http.Cookie{Name: "laundry_session", Value: washerToken})
	app.updateStatus(httptest.NewRecorder(), update)
	var status string
	if err := app.db.QueryRow("SELECT status FROM orders WHERE id = 'ORD-TEST'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "Dicuci" {
		t.Fatalf("cancelled order advanced to %q", status)
	}

	if filtered, err := app.listOrders(User{Role: "Kasir"}, "2000-01-01", "2000-01-01"); err != nil {
		t.Fatal(err)
	} else if len(filtered) != 0 {
		t.Fatalf("date filter returned orders from another date: %+v", filtered)
	}
}

func TestExistingDatabaseReceivesNewColumns(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE customers (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, phone TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE orders (
			id TEXT PRIMARY KEY, customer_id TEXT NOT NULL, weight_kg REAL NOT NULL,
			rate_per_kg INTEGER NOT NULL, total INTEGER NOT NULL,
			status TEXT NOT NULL, created_at TEXT NOT NULL,
			completed_at TEXT NOT NULL DEFAULT '', picked_up_at TEXT NOT NULL DEFAULT ''
		);`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO customers(id, name, phone) VALUES('PLG-OLD', 'Pelanggan Lama', '081234567804');
		INSERT INTO orders(id, customer_id, weight_kg, rate_per_kg, total, status, created_at)
		VALUES('ORD-OLD', 'PLG-OLD', 1, 7000, 7000, 'Diterima', '2026-11-15T10:00:00Z');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newApp(db); err != nil {
		t.Fatal(err)
	}

	for _, column := range []struct {
		table string
		name  string
	}{
		{"customers", "username"},
		{"orders", "cancelled_at"},
	} {
		if !hasTestColumn(t, db, column.table, column.name) {
			t.Errorf("migration did not add %s.%s", column.table, column.name)
		}
	}
	var preserved int
	if err := db.QueryRow("SELECT COUNT(*) FROM orders WHERE id = 'ORD-OLD'").Scan(&preserved); err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatal("schema migration should preserve existing order history")
	}
}

func newTestApp(t *testing.T) *App {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	app, err := newApp(db)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return app
}

func hasTestColumn(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		if name == column {
			return true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return false
}
