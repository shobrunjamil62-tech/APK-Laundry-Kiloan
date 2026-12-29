package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"html/template"
	"sync"
)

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
