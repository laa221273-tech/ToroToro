package app

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

type cityTariff struct {
	CityFeeKopecks int64 `json:"cityFeeKopecks"`
}

func (api orderAPI) deliveryTariff(w http.ResponseWriter, r *http.Request, _ adminSession) {
	var tariff cityTariff
	if err := api.db.QueryRow(r.Context(),
		`SELECT city_fee_kopecks FROM restaurant_delivery_tariff WHERE singleton`).Scan(&tariff.CityFeeKopecks); err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tariff)
}

func (api orderAPI) updateDeliveryTariff(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		CityFeeKopecks *int64 `json:"cityFeeKopecks"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.CityFeeKopecks == nil || *input.CityFeeKopecks < 0 || *input.CityFeeKopecks > maxOrderKopecks-freeDeliveryKopecks {
		apiError(w, http.StatusBadRequest, "Укажите допустимую стоимость доставки.", "cityFeeKopecks")
		return
	}
	fee := *input.CityFeeKopecks
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var previous int64
		if err := tx.QueryRow(ctx, `SELECT city_fee_kopecks FROM restaurant_delivery_tariff WHERE singleton FOR UPDATE`).Scan(&previous); err != nil {
			return err
		}
		if fee == previous {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE restaurant_delivery_tariff SET city_fee_kopecks = $1 WHERE singleton`, fee); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO operations_tariff_audit (admin_id, action, old_fee_kopecks, new_fee_kopecks)
			VALUES ($1, 'city_tariff', $2, $3)`, session.adminID, previous, fee)
		return err
	})
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cityTariff{fee})
}

type deliveryAdjustment struct {
	Mode            string `json:"mode"`
	DeliveryKopecks *int64 `json:"deliveryKopecks"`
	Consent         bool   `json:"consent"`
	Reason          string `json:"reason"`
}

func (input deliveryAdjustment) values() (fee int64, message string, err error) {
	switch input.Mode {
	case "waive":
		if input.DeliveryKopecks != nil && *input.DeliveryKopecks != 0 {
			return 0, "", catalogError{Status: http.StatusBadRequest, Message: "Для бесплатной доставки укажите нулевую плату.", Field: "deliveryKopecks"}
		}
		return 0, "Доставка для Вас будет бесплатная", nil
	case "checkpoint":
		if input.DeliveryKopecks == nil || *input.DeliveryKopecks <= 0 || *input.DeliveryKopecks > maxOrderKopecks {
			return 0, "", catalogError{Status: http.StatusBadRequest, Message: "Укажите согласованную стоимость доставки.", Field: "deliveryKopecks"}
		}
		if !input.Consent || !validOrderText(input.Reason, 1, 500) {
			return 0, "", catalogError{Status: http.StatusBadRequest, Message: "Нужны согласие гостя и причина изменения платы.", Field: "consent"}
		}
		return *input.DeliveryKopecks, "Стоимость доставки изменена по согласованию с Вами.", nil
	default:
		return 0, "", catalogError{Status: http.StatusBadRequest, Message: "Выберите действие с доставкой.", Field: "mode"}
	}
}

func (api orderAPI) adjustDeliveryFee(w http.ResponseWriter, r *http.Request, session adminSession) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil || number <= 0 {
		apiError(w, http.StatusBadRequest, "Некорректный номер заказа.", "number")
		return
	}
	var input deliveryAdjustment
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	fee, message, err := input.values()
	if err != nil {
		handleOrderError(w, err)
		return
	}
	ctx := r.Context()
	var result adminOrder
	err = pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		order, err := scanAdminOrder(tx.QueryRow(ctx, adminOrderSelect+` WHERE o.number = $1 FOR UPDATE OF o`, number))
		if err != nil {
			return err
		}
		result = order
		if order.Status != "new" || order.Fulfillment != "delivery" || order.SubtotalKopecks >= freeDeliveryKopecks {
			return catalogError{Status: http.StatusConflict, Message: "Изменение возможно только для нового заказа с платной доставкой."}
		}
		if input.Mode == "checkpoint" && !order.CanAdjustCheckpointFee {
			return catalogError{Status: http.StatusConflict, Message: "Согласованная стоимость доступна только для платной доставки на КПП."}
		}
		if order.DeliveryKopecks == fee {
			return nil
		}
		if fee > maxOrderKopecks-order.SubtotalKopecks {
			return catalogError{Status: http.StatusBadRequest, Message: "Сумма заказа слишком велика.", Field: "deliveryKopecks"}
		}
		total := order.SubtotalKopecks + fee
		if _, err := tx.Exec(ctx, `UPDATE guest_orders SET delivery_kopecks = $2, total_kopecks = $3,
			delivery_message = $4 WHERE number = $1`, number, fee, total, message); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO operations_tariff_audit
			(admin_id, order_number, action, old_fee_kopecks, new_fee_kopecks, old_total_kopecks, new_total_kopecks, consent, reason)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, session.adminID, number, input.Mode, order.DeliveryKopecks, fee,
			order.TotalKopecks, total, input.Consent, input.Reason); err != nil {
			return err
		}
		result.DeliveryKopecks, result.TotalKopecks, result.DeliveryMessage = fee, total, &message
		result.CanAdjustCheckpointFee = order.CanAdjustCheckpointFee && fee > 0
		return nil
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
