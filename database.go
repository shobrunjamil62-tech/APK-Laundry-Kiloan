package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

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

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}
