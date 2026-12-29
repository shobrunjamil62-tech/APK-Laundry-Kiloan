package main

import "time"
import "os"

const (
	defaultRatePerKg = int64(7000)
	serverTimeout    = 5 * time.Second
	sessionCookie    = "laundry_session"

	roleCustomer = "Pelanggan"
	roleCashier  = "Kasir"
	roleWasher   = "Petugas Cuci"
	roleOwner    = "Pemilik"

	statusReceived  = "Diterima"
	statusWashing   = "Dicuci"
	statusDone      = "Selesai"
	statusCancelled = "Batal"
)

var (
	databaseFile  = envOrDefault("DATABASE_PATH", "laundry.db")
	serverAddress = envOrDefault("SERVER_ADDRESS", "127.0.0.1:8080")
)

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

var demoAccounts = []struct {
	username string
	name     string
	role     string
	password string
}{
	{"kasir", "Kasir Demo", roleCashier, "kasir123"},
	{"cuci", "Petugas Cuci Demo", roleWasher, "cuci123"},
	{"pemilik", "Pemilik Demo", roleOwner, "pemilik123"},
}
