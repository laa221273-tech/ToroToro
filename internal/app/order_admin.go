package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Keep Tomsk time available in the minimal runtime image.
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type adminOrder struct {
	orderStatus
	CanAdjustCheckpointFee bool        `json:"canAdjustCheckpointFee"`
	Fulfillment            string      `json:"fulfillment"`
	Name                   string      `json:"name"`
	Phone                  string      `json:"phone"`
	Address                *string     `json:"address,omitempty"`
	PaymentMethod          string      `json:"paymentMethod"`
	Items                  []orderLine `json:"items"`
	SubtotalKopecks        int64       `json:"subtotalKopecks"`
	DeliveryKopecks        int64       `json:"deliveryKopecks"`
	TotalKopecks           int64       `json:"totalKopecks"`
}

type archiveSummary struct {
	OrderCount     int   `json:"orderCount"`
	ItemCount      int   `json:"itemCount"`
	RevenueKopecks int64 `json:"revenueKopecks"`
	PaidDeliveries int   `json:"paidDeliveries"`
	FreeDeliveries int   `json:"freeDeliveries"`
}

const adminOrderSelect = `SELECT o.number, o.status, o.created_at, o.decline_reason, o.paid_at,
	o.fulfillment, o.customer_name, o.phone, o.address, o.payment_method,
	o.subtotal_kopecks, o.delivery_kopecks, o.total_kopecks, o.scheduled_for, o.delivery_message,
	COALESCE((SELECT jsonb_agg(jsonb_build_object('dishId', i.dish_id, 'name', i.name,
		'composition', i.composition, 'quantity', i.quantity, 'unitPriceKopecks', i.unit_price_kopecks,
		'lineTotalKopecks', i.quantity * i.unit_price_kopecks) ORDER BY i.position)
		FROM guest_order_items i WHERE i.order_number = o.number), '[]'::jsonb)
	FROM guest_orders o`

func scanAdminOrder(row pgx.Row) (adminOrder, error) {
	var result adminOrder
	err := row.Scan(&result.Number, &result.Status, &result.CreatedAt, &result.Reason, &result.PaidAt,
		&result.Fulfillment, &result.Name, &result.Phone, &result.Address, &result.PaymentMethod,
		&result.SubtotalKopecks, &result.DeliveryKopecks, &result.TotalKopecks,
		&result.ScheduledFor, &result.DeliveryMessage, &result.Items)
	result.CanAdjustCheckpointFee = result.Status == "new" && result.Fulfillment == "delivery" &&
		result.SubtotalKopecks < freeDeliveryKopecks && result.DeliveryKopecks > 0 &&
		result.Address != nil && isCheckpoint(*result.Address)
	return result, err
}

func (api orderAPI) listAdminOrders(ctx context.Context, clause string, args ...any) ([]adminOrder, error) {
	result := []adminOrder{}
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, adminOrderSelect+clause, args...)
		if err != nil {
			return err
		}
		result, err = pgx.AppendRows(result, rows, func(row pgx.CollectableRow) (adminOrder, error) {
			return scanAdminOrder(row)
		})
		return err
	})
	return result, err
}

func (api orderAPI) queue(w http.ResponseWriter, r *http.Request, _ adminSession) {
	orders, err := api.listAdminOrders(r.Context(),
		` WHERE o.status IN ('new', 'accepted') ORDER BY o.created_at, o.number`)
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Orders []adminOrder `json:"orders"`
	}{orders})
}

func (api orderAPI) archive(w http.ResponseWriter, r *http.Request, _ adminSession) {
	day, ok := readReportPeriod(w, r, false)
	if !ok {
		return
	}
	orders, err := api.listAdminOrders(r.Context(),
		` WHERE o.status = 'paid' AND o.paid_at >= $1 AND o.paid_at < $2 ORDER BY o.paid_at, o.number`,
		day.start.UTC(), day.end.UTC())
	if err != nil {
		handleOrderError(w, err)
		return
	}
	summary := archiveSummary{OrderCount: len(orders)}
	for _, order := range orders {
		summary.RevenueKopecks += order.TotalKopecks
		for _, item := range order.Items {
			summary.ItemCount += item.Quantity
		}
		if order.Fulfillment == "delivery" {
			if order.DeliveryKopecks == 0 {
				summary.FreeDeliveries++
			} else {
				summary.PaidDeliveries++
			}
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Date    string         `json:"date"`
		Orders  []adminOrder   `json:"orders"`
		Summary archiveSummary `json:"summary"`
	}{day.start.Format(time.DateOnly), orders, summary})
}

func (api orderAPI) decision(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	reason := strings.TrimSpace(input.Reason)
	switch input.Decision {
	case "accept":
		if reason != "" {
			apiError(w, http.StatusBadRequest, "Причина указывается при отказе.", "reason")
			return
		}
		api.transition(w, r, session, "new", "accepted", "")
	case "decline":
		if reason == "" || utf8.RuneCountInString(reason) > 500 || strings.ContainsRune(reason, 0) {
			apiError(w, http.StatusBadRequest, "Укажите причину отказа до 500 символов.", "reason")
			return
		}
		api.transition(w, r, session, "new", "declined", reason)
	default:
		apiError(w, http.StatusBadRequest, "Выберите подтверждение или отказ.", "decision")
	}
}

func (api orderAPI) payment(w http.ResponseWriter, r *http.Request, session adminSession) {
	api.transition(w, r, session, "accepted", "paid", "")
}

func (api orderAPI) transition(w http.ResponseWriter, r *http.Request, session adminSession, from, to, reason string) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil || number <= 0 {
		apiError(w, http.StatusBadRequest, "Некорректный номер заказа.", "number")
		return
	}
	var result adminOrder
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var current string
		if err := tx.QueryRow(ctx, `SELECT status FROM guest_orders WHERE number = $1 FOR UPDATE`, number).Scan(&current); err != nil {
			return err
		}
		switch {
		case current == from:
			if _, err := tx.Exec(ctx, `UPDATE guest_orders
				SET status = $2, decline_reason = NULLIF($3, ''),
					paid_at = CASE WHEN $2 = 'paid' THEN clock_timestamp() END
				WHERE number = $1`, number, to, reason); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO guest_order_history (order_number, admin_id, from_status, to_status)
				VALUES ($1, $2, $3, $4)`, number, session.adminID, from, to); err != nil {
				return err
			}
		case current == "paid" && to == "paid":
			// Simultaneous or retried confirmations return the original payment.
		default:
			return catalogError{Status: http.StatusConflict, Message: "Статус заказа уже изменился."}
		}
		var scanErr error
		result, scanErr = scanAdminOrder(tx.QueryRow(ctx, adminOrderSelect+` WHERE o.number = $1`, number))
		return scanErr
	})
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "Заказ не найден.", "")
		return
	}
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
