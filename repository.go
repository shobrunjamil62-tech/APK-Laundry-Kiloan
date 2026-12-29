package main

import (
	"strings"
)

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
	if user.Role == roleCustomer {
		conditions = append(conditions, "o.customer_id = ?")
		args = append(args, user.CustomerID)
	} else if user.Role == roleCashier || user.Role == roleOwner {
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
