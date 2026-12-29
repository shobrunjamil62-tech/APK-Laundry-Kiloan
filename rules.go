package main

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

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
	return (order.Status == statusReceived || order.Status == statusWashing || order.Status == statusDone) &&
		order.CancelledAt == "" &&
		order.PaymentID == "" && order.PickedUpAt == ""
}

func canTransition(current, next string) bool {
	return (current == statusReceived && next == statusWashing) ||
		(current == statusWashing && next == statusDone)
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

func formatRupiah(amount int64) string {
	digits := strconv.FormatInt(amount, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "." + digits[i:]
	}
	return "Rp " + digits
}
