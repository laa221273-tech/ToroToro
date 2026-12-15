package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	contactRetentionWindow  = 30 * 24 * time.Hour
	contactRetentionColumns = "status, contact_retention_reason, contact_retention_at, contact_erase_by, contacts_erased_at"
)

type orderContactRetention struct {
	Status      string     `json:"status"`
	Reason      *string    `json:"reason,omitempty"`
	EffectiveAt *time.Time `json:"effectiveAt,omitempty"`
	EraseBy     *time.Time `json:"eraseBy,omitempty"`
	ErasedAt    *time.Time `json:"erasedAt,omitempty"`
}

func (value *orderContactRetention) scanFields() []any {
	return []any{&value.Status, &value.Reason, &value.EffectiveAt, &value.EraseBy, &value.ErasedAt}
}

func contactOrderNumber(w http.ResponseWriter, r *http.Request) (int64, bool) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil || number <= 0 {
		apiError(w, http.StatusBadRequest, "Некорректный номер заказа.", "")
		return 0, false
	}
	return number, true
}

func writeContactRetention(w http.ResponseWriter, value orderContactRetention, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "Заказ не найден.", "")
		return
	}
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (api orderAPI) getContactRetention(w http.ResponseWriter, r *http.Request, _ adminSession) {
	number, ok := contactOrderNumber(w, r)
	if !ok {
		return
	}
	var value orderContactRetention
	err := api.db.QueryRow(r.Context(), "SELECT "+contactRetentionColumns+" FROM guest_orders WHERE number=$1", number).
		Scan(value.scanFields()...)
	writeContactRetention(w, value, err)
}

func (api orderAPI) changeContactRetention(w http.ResponseWriter, r *http.Request, session adminSession) {
	number, ok := contactOrderNumber(w, r)
	if !ok {
		return
	}
	var input struct {
		Reason      string     `json:"reason"`
		EffectiveAt *time.Time `json:"effectiveAt"`
	}
	if r.Method == http.MethodPut {
		if !decodeJSON(w, r, &input) {
			return
		}
		if input.Reason != "purpose_ended" && input.Reason != "consent_withdrawn" {
			apiError(w, http.StatusBadRequest, "Укажите основание прекращения хранения.", "reason")
			return
		}
		if input.EffectiveAt != nil && input.EffectiveAt.IsZero() {
			apiError(w, http.StatusBadRequest, "Укажите время наступления основания.", "effectiveAt")
			return
		}
	}
	ctx := r.Context()
	var value orderContactRetention
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var createdAt, terminalAt, now time.Time
		var hadName, hadAddress bool
		if err := tx.QueryRow(ctx, "SELECT "+contactRetentionColumns+`,
			created_at, COALESCE(paid_at, (SELECT created_at FROM guest_order_history
				WHERE order_number=o.number AND to_status='declined'), created_at),
			clock_timestamp(), customer_name <> '', address IS NOT NULL
			FROM guest_orders o WHERE number=$1 FOR UPDATE`, number).
			Scan(append(value.scanFields(), &createdAt, &terminalAt, &now, &hadName, &hadAddress)...); err != nil {
			return err
		}
		if value.ErasedAt != nil {
			if r.Method == http.MethodPost {
				return nil
			}
			return catalogError{Status: http.StatusConflict, Message: "Контактные данные заказа уже уничтожены."}
		}
		if value.Status != "paid" && value.Status != "declined" {
			return catalogError{Status: http.StatusConflict, Message: "Управлять сроком хранения можно только для оплаченного или отклонённого заказа."}
		}
		switch r.Method {
		case http.MethodPut:
			effectiveAt := now.UTC()
			if input.EffectiveAt != nil {
				effectiveAt = input.EffectiveAt.UTC().Truncate(time.Microsecond)
			}
			earliest := createdAt
			if input.Reason == "purpose_ended" {
				earliest = terminalAt
			}
			if effectiveAt.Before(earliest) || effectiveAt.After(now) {
				return catalogError{http.StatusBadRequest, "Время основания должно быть не раньше соответствующего события и не позже текущего времени.", "effectiveAt"}
			}
			eraseBy := effectiveAt.Add(contactRetentionWindow)
			if value.EraseBy != nil && !eraseBy.Before(*value.EraseBy) {
				if input.Reason == *value.Reason && (input.EffectiveAt == nil || effectiveAt.Equal(*value.EffectiveAt)) {
					return nil
				}
				return catalogError{Status: http.StatusConflict, Message: "По заказу уже действует тот же или более ранний срок уничтожения."}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE guest_orders SET contact_retention_reason=$2, contact_retention_at=$3, contact_erase_by=$4
				WHERE number=$1`, number, input.Reason, effectiveAt, eraseBy); err != nil {
				return err
			}
			value.Reason, value.EffectiveAt, value.EraseBy = &input.Reason, &effectiveAt, &eraseBy
			return recordContactAudit(ctx, tx, number, value, "contact_scheduled", &session.adminID, false, false)
		case http.MethodDelete:
			if value.Reason == nil {
				return nil
			}
			if _, err := tx.Exec(ctx, `
				UPDATE guest_orders SET contact_retention_reason=NULL, contact_retention_at=NULL, contact_erase_by=NULL
				WHERE number=$1`, number); err != nil {
				return err
			}
			if err := recordContactAudit(ctx, tx, number, value, "contact_schedule_cleared", &session.adminID, false, false); err != nil {
				return err
			}
			value.Reason, value.EffectiveAt, value.EraseBy = nil, nil, nil
			return nil
		case http.MethodPost:
			if value.Reason == nil {
				return catalogError{Status: http.StatusConflict, Message: "Сначала укажите основание уничтожения контактных данных."}
			}
			return eraseOrderContacts(ctx, tx, number, &value, &session.adminID, hadName, hadAddress)
		}
		return catalogError{Status: http.StatusMethodNotAllowed, Message: "Недопустимый способ запроса."}
	})
	writeContactRetention(w, value, err)
}

func recordContactAudit(ctx context.Context, tx pgx.Tx, number int64, value orderContactRetention, action string, adminID *string, hadName, hadAddress bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO guest_order_contact_audit (order_number, action, reason, effective_at, erase_by, actor, removed_name, removed_address, created_at)
		VALUES ($1,$2,$3,$4,$5,COALESCE((SELECT username FROM admin_accounts WHERE id=$6), 'Фоновая обработка'),
			$7,$8,COALESCE($9, clock_timestamp()))`,
		number, action, value.Reason, value.EffectiveAt, value.EraseBy, adminID, hadName, hadAddress, value.ErasedAt)
	return err
}

func eraseOrderContacts(ctx context.Context, tx pgx.Tx, number int64, value *orderContactRetention, adminID *string, hadName, hadAddress bool) error {
	if err := tx.QueryRow(ctx, `
		UPDATE guest_orders SET customer_name='', phone='', address=NULL, status_token_hash=NULL, contacts_erased_at=clock_timestamp()
		WHERE number=$1 RETURNING contacts_erased_at`, number).Scan(&value.ErasedAt); err != nil {
		return err
	}
	// Preserve the used key so that retrying an old checkout cannot create a duplicate order.
	if _, err := tx.Exec(ctx, "UPDATE guest_order_attempts SET request_hash=NULL WHERE order_number=$1", number); err != nil {
		return err
	}
	action := "contact_erased_manual"
	if adminID == nil {
		action = "contact_erased_automatic"
	}
	return recordContactAudit(ctx, tx, number, *value, action, adminID, hadName, hadAddress)
}

func (api orderAPI) eraseNextDueContacts(ctx context.Context, cutoff time.Time) (bool, error) {
	erased := false
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var number int64
		var hadName, hadAddress bool
		var value orderContactRetention
		err := tx.QueryRow(ctx, "SELECT "+contactRetentionColumns+`, number, customer_name <> '', address IS NOT NULL FROM guest_orders
			WHERE contact_erase_by <= $1 AND contacts_erased_at IS NULL
			ORDER BY contact_erase_by, number LIMIT 1 FOR UPDATE SKIP LOCKED`, cutoff).
			Scan(append(value.scanFields(), &number, &hadName, &hadAddress)...)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		erased = true
		return eraseOrderContacts(ctx, tx, number, &value, nil, hadName, hadAddress)
	})
	return erased && err == nil, err
}

// RunOrderContactRetention processes explicitly scheduled contact erasures.
func RunOrderContactRetention(ctx context.Context, db catalogDatabase) {
	api := orderAPI{db: db}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		for {
			erased, err := api.eraseNextDueContacts(ctx, time.Now())
			if err != nil && ctx.Err() == nil {
				slog.Error("order contact erasure failed", "error", err)
			}
			if !erased {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
