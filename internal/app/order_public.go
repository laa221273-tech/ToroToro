package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	freeDeliveryKopecks = 100_000
	maxOrderKopecks     = 1<<53 - 1
	guestOrderLimit     = 300
)

type orderItemRequest struct {
	DishID   string `json:"dishId"`
	Quantity int    `json:"quantity"`
}

type orderQuoteRequest struct {
	Fulfillment  string             `json:"fulfillment"`
	Items        []orderItemRequest `json:"items"`
	Address      string             `json:"address,omitempty"`
	ScheduledFor string             `json:"scheduledFor,omitempty"`
}

type orderCreateRequest struct {
	orderQuoteRequest
	QuoteVersion   string `json:"quoteVersion"`
	Name           string `json:"name"` // Legacy retries may include it in their stored fingerprint.
	Phone          string `json:"phone"`
	Address        string `json:"address,omitempty"`
	Consent        bool   `json:"consent"` // Legacy retries may include consent and its version in the fingerprint.
	PaymentMethod  string `json:"paymentMethod"`
	ConsentVersion string `json:"consentVersion,omitempty"`
}

type orderLine struct {
	DishID           string `json:"dishId"`
	Name             string `json:"name"`
	Composition      string `json:"composition"`
	Quantity         int    `json:"quantity"`
	UnitPriceKopecks int64  `json:"unitPriceKopecks"`
	LineTotalKopecks int64  `json:"lineTotalKopecks"`
}

type orderQuote struct {
	Fulfillment        string      `json:"fulfillment"`
	Items              []orderLine `json:"items"`
	UnavailableDishIDs []string    `json:"unavailableDishIds"`
	SubtotalKopecks    int64       `json:"subtotalKopecks"`
	DeliveryKopecks    int64       `json:"deliveryKopecks"`
	TotalKopecks       int64       `json:"totalKopecks"`
	ScheduledFor       *time.Time  `json:"scheduledFor,omitempty"`
	Version            string      `json:"version"`
}

type orderStatus struct {
	Number          int64      `json:"number"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"createdAt"`
	Reason          *string    `json:"reason,omitempty"`
	PaidAt          *time.Time `json:"paidAt,omitempty"`
	ScheduledFor    *time.Time `json:"scheduledFor,omitempty"`
	DeliveryKopecks int64      `json:"deliveryKopecks"`
	TotalKopecks    int64      `json:"totalKopecks"`
	DeliveryMessage *string    `json:"deliveryMessage,omitempty"`
}

func (request *orderQuoteRequest) validate() error {
	request.Address = strings.TrimSpace(request.Address)
	if request.Fulfillment != "delivery" && request.Fulfillment != "pickup" {
		return catalogError{Status: http.StatusBadRequest, Message: "Выберите доставку или самовывоз.", Field: "fulfillment"}
	}
	if len(request.Items) == 0 || len(request.Items) > 100 {
		return catalogError{Status: http.StatusBadRequest, Message: "В заказе может быть от 1 до 100 разных блюд.", Field: "items"}
	}
	seen := make(map[string]bool, len(request.Items))
	for i := range request.Items {
		item := &request.Items[i]
		item.DishID = strings.ToLower(item.DishID)
		if !catalogID.MatchString(item.DishID) || item.Quantity < 1 || item.Quantity > 99 || seen[item.DishID] {
			return catalogError{Status: http.StatusBadRequest, Message: "Проверьте блюда и их количество в заказе.", Field: "items"}
		}
		seen[item.DishID] = true
	}
	slices.SortFunc(request.Items, func(a, b orderItemRequest) int { return strings.Compare(a.DishID, b.DishID) })
	return nil
}

func (request *orderCreateRequest) validate() error {
	if err := request.orderQuoteRequest.validate(); err != nil {
		return err
	}
	phone, ok := normalizeOrderPhone(request.Phone)
	if !ok {
		return catalogError{Status: http.StatusBadRequest, Message: "Проверьте номер телефона.", Field: "phone"}
	}
	request.Phone = phone
	request.Address = strings.TrimSpace(request.Address)
	if request.Fulfillment == "pickup" {
		request.Address = ""
	}
	// Keep the create payload's original field order for idempotent retries of
	// orders accepted before address-aware quotes were introduced.
	request.orderQuoteRequest.Address = request.Address
	if request.PaymentMethod != "cash" && request.PaymentMethod != "card" {
		return catalogError{Status: http.StatusBadRequest, Message: "Выберите оплату наличными или картой при получении.", Field: "paymentMethod"}
	}
	if _, err := hex.DecodeString(request.QuoteVersion); err != nil || len(request.QuoteVersion) != 64 ||
		request.QuoteVersion != strings.ToLower(request.QuoteVersion) {
		return catalogError{Status: http.StatusBadRequest, Message: "Запросите актуальный расчёт заказа.", Field: "quoteVersion"}
	}
	return nil
}

func validOrderText(value string, min, max int) bool {
	size := utf8.RuneCountInString(value)
	return size >= min && size <= max && !strings.ContainsFunc(value, unicode.IsControl)
}

var orderPhoneFormat = regexp.MustCompile(`^\+?(?:[0-9][0-9 .-]*)?(?:\([0-9]{2,5}\)[ .-]*)?[0-9][0-9 .-]*[0-9]$`)

func normalizeOrderPhone(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) > 40 || !orderPhoneFormat.MatchString(value) {
		return "", false
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, value)
	if strings.HasPrefix(value, "+") {
		if len(digits) < 10 || len(digits) > 15 || digits[0] == '0' ||
			(digits[0] == '7' && len(digits) != 11) {
			return "", false
		}
		return "+" + digits, true
	}
	switch {
	case len(digits) == 10:
		return "+7" + digits, true
	case len(digits) == 11 && (digits[0] == '7' || digits[0] == '8'):
		return "+7" + digits[1:], true
	default:
		return "", false
	}
}

func orderKey(r *http.Request, header string) ([32]byte, bool) {
	values := r.Header.Values(header)
	if len(values) != 1 || len(values[0]) != base64.RawURLEncoding.EncodedLen(32) {
		return [32]byte{}, false
	}
	value, err := base64.RawURLEncoding.Strict().DecodeString(values[0])
	if err != nil || len(value) != 32 {
		return [32]byte{}, false
	}
	return sha256.Sum256(value), true
}

func (api orderAPI) quote(w http.ResponseWriter, r *http.Request) {
	if !api.allowGuestOrder(w, r) {
		return
	}
	var request orderQuoteRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := request.validate(); err != nil {
		handleOrderError(w, err)
		return
	}
	var response orderQuote
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		response, err = api.calculateQuote(ctx, tx, request, false)
		return err
	})
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (api orderAPI) calculateQuote(ctx context.Context, tx pgx.Tx, request orderQuoteRequest, lockMenu bool) (orderQuote, error) {
	quote := orderQuote{Fulfillment: request.Fulfillment, Items: []orderLine{}, UnavailableDishIDs: []string{}}
	ids := make([]string, len(request.Items))
	for i, item := range request.Items {
		ids[i] = item.DishID
	}
	query := `
		SELECT d.id::text, d.name, d.composition, COALESCE(` + effectiveMenuDiscount + `, d.price_kopecks), (c.published AND d.published AND d.available)
		FROM menu_items d JOIN menu_categories c ON c.id = d.category_id
		WHERE d.id = ANY(ARRAY(SELECT unnest($1::text[])::uuid))
		ORDER BY d.id`
	if lockMenu {
		// Hold both dish and category rows until the snapshot and order commit.
		query += " FOR SHARE OF d, c"
	}
	rows, err := tx.Query(ctx, query, ids)
	if err != nil {
		return quote, err
	}
	defer rows.Close()
	available := make(map[string]orderLine, len(ids))
	for rows.Next() {
		var line orderLine
		var sellable bool
		if err := rows.Scan(&line.DishID, &line.Name, &line.Composition, &line.UnitPriceKopecks, &sellable); err != nil {
			return quote, err
		}
		if sellable {
			available[line.DishID] = line
		}
	}
	if err := rows.Err(); err != nil {
		return quote, err
	}
	for _, item := range request.Items {
		line, ok := available[item.DishID]
		if !ok {
			quote.UnavailableDishIDs = append(quote.UnavailableDishIDs, item.DishID)
			continue
		}
		line.Quantity = item.Quantity
		if line.UnitPriceKopecks > (maxOrderKopecks-quote.SubtotalKopecks)/int64(item.Quantity) {
			return quote, catalogError{Status: http.StatusUnprocessableEntity, Message: "Сумма заказа слишком велика.", Field: "items"}
		}
		line.LineTotalKopecks = line.UnitPriceKopecks * int64(item.Quantity)
		quote.SubtotalKopecks += line.LineTotalKopecks
		quote.Items = append(quote.Items, line)
	}
	rules, cityFee, now, err := loadOrderRules(ctx, tx, lockMenu)
	if err != nil {
		return quote, err
	}
	if request.Fulfillment == "delivery" {
		if err := validateDeliveryAddress(request.Address, rules.ContactPhone, lockMenu); err != nil {
			return quote, err
		}
	}
	quote.ScheduledFor, err = rules.checkTime(now, request.ScheduledFor)
	if err != nil {
		return quote, err
	}
	if len(quote.Items) != 0 {
		quote.DeliveryKopecks = deliveryCharge(request.Fulfillment, request.Address, quote.SubtotalKopecks, cityFee)
	}
	if quote.DeliveryKopecks > maxOrderKopecks-quote.SubtotalKopecks {
		return quote, catalogError{Status: http.StatusUnprocessableEntity, Message: "Сумма заказа слишком велика.", Field: "items"}
	}
	quote.TotalKopecks = quote.SubtotalKopecks + quote.DeliveryKopecks
	// A version binds the displayed snapshot and fulfillment fee to this attempt.
	encoded, err := json.Marshal(quote)
	if err != nil {
		return quote, err
	}
	sum := sha256.Sum256(encoded)
	quote.Version = hex.EncodeToString(sum[:])
	return quote, nil
}

type changedOrderQuote struct{ Quote orderQuote }

func (e changedOrderQuote) Error() string {
	return "Состав или стоимость заказа изменились."
}

func (api orderAPI) create(w http.ResponseWriter, r *http.Request) {
	if !api.allowGuestOrder(w, r) {
		return
	}
	key, ok := orderKey(r, "Idempotency-Key")
	if !ok {
		apiError(w, http.StatusBadRequest, "Не удалось определить попытку заказа.", "idempotencyKey")
		return
	}
	token, ok := orderKey(r, "X-Order-Token")
	if !ok || token == key {
		apiError(w, http.StatusBadRequest, "Не удалось подготовить доступ к статусу.", "orderToken")
		return
	}
	var request orderCreateRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	// Fingerprint the submitted fields before validation normalizes any of them.
	// Ignore the discontinued name and consent fields in new attempts.
	fingerprintRequest := request
	fingerprintRequest.Name = ""
	fingerprintRequest.Consent = false
	fingerprintRequest.ConsentVersion = ""
	encoded, err := json.Marshal(fingerprintRequest)
	if err != nil {
		handleOrderError(w, err)
		return
	}
	response, replay, err := api.placeOrder(r.Context(), request, key, token, sha256.Sum256(encoded))
	var changed changedOrderQuote
	if errors.As(err, &changed) {
		writeJSON(w, http.StatusConflict, struct {
			Message string     `json:"message"`
			Field   string     `json:"field"`
			Quote   orderQuote `json:"quote"`
		}{Message: changed.Error(), Field: "quoteVersion", Quote: changed.Quote})
		return
	}
	if err != nil {
		handleOrderError(w, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	writeJSON(w, status, response)
}

func (api orderAPI) placeOrder(ctx context.Context, request orderCreateRequest, key, token, requestHash [32]byte) (orderStatus, bool, error) {
	var response orderStatus
	var replay bool
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		// Serialize identical attempts even before their unique row exists.
		lock := int64(binary.BigEndian.Uint64(key[:8]))
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", lock); err != nil {
			return err
		}
		var storedRequestHash, storedTokenHash []byte
		err := tx.QueryRow(ctx, `
			SELECT o.number, o.status, o.created_at, o.decline_reason, o.paid_at, o.scheduled_for, o.delivery_kopecks, o.total_kopecks, o.delivery_message, a.request_hash, o.status_token_hash
			FROM guest_order_attempts a JOIN guest_orders o ON o.number = a.order_number
			WHERE a.key_hash = $1`, key[:]).
			Scan(&response.Number, &response.Status, &response.CreatedAt, &response.Reason, &response.PaidAt,
				&response.ScheduledFor, &response.DeliveryKopecks, &response.TotalKopecks, &response.DeliveryMessage,
				&storedRequestHash, &storedTokenHash)
		if err == nil {
			if storedRequestHash == nil {
				return catalogError{Status: http.StatusConflict, Message: "Для этой попытки доступ к сохранённому заказу закрыт.", Field: "idempotencyKey"}
			}
			if subtle.ConstantTimeCompare(storedTokenHash, token[:]) != 1 {
				return catalogError{Status: http.StatusConflict, Message: "Для этой попытки уже сохранён другой заказ.", Field: "idempotencyKey"}
			}
			matches := subtle.ConstantTimeCompare(storedRequestHash, requestHash[:]) == 1
			if !matches && request.Consent {
				withoutName := request
				withoutName.Name = ""
				for _, legacyRequest := range []orderCreateRequest{withoutName, request} {
					legacy, err := json.Marshal(legacyRequest)
					if err != nil {
						return err
					}
					legacyHash := sha256.Sum256(legacy)
					if subtle.ConstantTimeCompare(storedRequestHash, legacyHash[:]) == 1 {
						matches = true
						break
					}
				}
			}
			if !matches {
				return catalogError{Status: http.StatusConflict, Message: "Для этой попытки уже сохранён другой заказ.", Field: "idempotencyKey"}
			}
			replay = true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := request.validate(); err != nil {
			return err
		}
		quote, err := api.calculateQuote(ctx, tx, request.orderQuoteRequest, true)
		if err != nil {
			return err
		}
		if request.QuoteVersion != quote.Version || len(quote.UnavailableDishIDs) != 0 {
			return changedOrderQuote{Quote: quote}
		}
		response, err = insertGuestOrder(ctx, tx, request, quote, key, token, requestHash)
		return err
	})
	return response, replay, err
}

func insertGuestOrder(ctx context.Context, tx pgx.Tx, request orderCreateRequest, quote orderQuote, key, token, requestHash [32]byte) (orderStatus, error) {
	var response orderStatus
	err := tx.QueryRow(ctx, `
		INSERT INTO guest_orders (status, status_token_hash, fulfillment, phone, address,
			payment_method, subtotal_kopecks, delivery_kopecks, total_kopecks, scheduled_for)
		VALUES ('new', $1, $2, $3, NULLIF($4, ''), $5, $6, $7, $8, $9)
		ON CONFLICT (status_token_hash) DO NOTHING
		RETURNING number, status, created_at, scheduled_for, delivery_kopecks, total_kopecks`, token[:], request.Fulfillment, request.Phone, request.Address,
		request.PaymentMethod, quote.SubtotalKopecks, quote.DeliveryKopecks, quote.TotalKopecks, quote.ScheduledFor).
		Scan(&response.Number, &response.Status, &response.CreatedAt, &response.ScheduledFor, &response.DeliveryKopecks, &response.TotalKopecks)
	if errors.Is(err, pgx.ErrNoRows) {
		return response, catalogError{Status: http.StatusConflict, Message: "Подготовьте новый доступ к статусу.", Field: "orderToken"}
	}
	if err != nil {
		return response, err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"guest_order_items"},
		[]string{"order_number", "position", "dish_id", "name", "composition", "quantity", "unit_price_kopecks"},
		pgx.CopyFromSlice(len(quote.Items), func(i int) ([]any, error) {
			item := quote.Items[i]
			var dishID pgtype.UUID
			if err := dishID.Scan(item.DishID); err != nil {
				return nil, err
			}
			return []any{response.Number, i, dishID, item.Name, item.Composition, item.Quantity, item.UnitPriceKopecks}, nil
		})); err != nil {
		return response, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO guest_order_attempts (key_hash, request_hash, order_number)
		VALUES ($1, $2, $3)`, key[:], requestHash[:], response.Number); err != nil {
		return response, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO guest_order_history (order_number, to_status) VALUES ($1, 'new')", response.Number)
	return response, err
}

func (api orderAPI) status(w http.ResponseWriter, r *http.Request) {
	if !api.allowGuestOrder(w, r) {
		return
	}
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	token, ok := orderKey(r, "X-Order-Token")
	if err != nil || number <= 0 || !ok {
		apiError(w, http.StatusNotFound, "Заказ не найден.", "")
		return
	}
	var result orderStatus
	err = api.db.QueryRow(r.Context(), `
		SELECT number, status, created_at, decline_reason, paid_at, scheduled_for, delivery_kopecks, total_kopecks, delivery_message FROM guest_orders
		WHERE number = $1 AND status_token_hash = $2`, number, token[:]).
		Scan(&result.Number, &result.Status, &result.CreatedAt, &result.Reason, &result.PaidAt, &result.ScheduledFor, &result.DeliveryKopecks, &result.TotalKopecks, &result.DeliveryMessage)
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

func (api orderAPI) allowGuestOrder(w http.ResponseWriter, r *http.Request) bool {
	key := sha256.Sum256([]byte(loginPeer(r, api.trustCaddyProxy)))
	var attempts int
	err := api.db.QueryRow(r.Context(), `
		WITH expired AS (
			DELETE FROM guest_order_requests WHERE key_hash IN (
				SELECT key_hash FROM guest_order_requests
				WHERE key_hash <> $1 AND window_started_at < now() - interval '1 day'
				ORDER BY window_started_at LIMIT 64 FOR UPDATE SKIP LOCKED
			)
		)
		INSERT INTO guest_order_requests (key_hash, attempts, window_started_at)
		VALUES ($1, 1, now())
		ON CONFLICT (key_hash) DO UPDATE SET
			attempts = CASE WHEN guest_order_requests.window_started_at <= now() - interval '5 minutes'
				THEN 1 ELSE least(guest_order_requests.attempts + 1, $2::integer + 1) END,
			window_started_at = CASE WHEN guest_order_requests.window_started_at <= now() - interval '5 minutes'
				THEN now() ELSE guest_order_requests.window_started_at END
		RETURNING attempts`, key[:], guestOrderLimit).Scan(&attempts)
	if err != nil {
		handleOrderError(w, err)
		return false
	}
	if attempts > guestOrderLimit {
		w.Header().Set("Retry-After", "300")
		apiError(w, http.StatusTooManyRequests, "Слишком много запросов. Повторите позже.", "")
		return false
	}
	return true
}

func handleOrderError(w http.ResponseWriter, err error) {
	var problem catalogError
	if errors.As(err, &problem) {
		apiError(w, problem.Status, problem.Message, problem.Field)
		return
	}
	// PostgreSQL error details can contain the submitted contact data and hashes.
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		slog.Error("order request failed", "sqlstate", databaseError.Code)
	} else {
		slog.Error("order request failed")
	}
	apiError(w, http.StatusInternalServerError, "Не удалось выполнить запрос.", "")
}
