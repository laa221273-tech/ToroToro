package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type catalogDatabase interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Begin(context.Context) (pgx.Tx, error)
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

type catalogAPI struct {
	db              catalogDatabase
	mediaDir        string
	trustCaddyProxy bool
}

func (api catalogAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/menu", api.publicMenu)
	mux.HandleFunc("POST /api/v1/admin/session", api.login)
	mux.HandleFunc("GET /api/v1/admin/session", api.protected(false, api.currentSession))
	mux.HandleFunc("DELETE /api/v1/admin/session", api.protected(true, api.logout))
	mux.HandleFunc("GET /api/v1/admin/catalog", api.protected(false, api.adminCatalog))
	mux.HandleFunc("POST /api/v1/admin/categories", api.protected(true, api.saveCategory))
	mux.HandleFunc("PUT /api/v1/admin/categories/{id}", api.protected(true, api.saveCategory))
	mux.HandleFunc("DELETE /api/v1/admin/categories/{id}", api.protected(true, api.deleteCategory))
	mux.HandleFunc("POST /api/v1/admin/dishes", api.protected(true, api.saveDish))
	mux.HandleFunc("PUT /api/v1/admin/dishes/{id}", api.protected(true, api.saveDish))
	mux.HandleFunc("DELETE /api/v1/admin/dishes/{id}", api.protected(true, api.deleteDish))
	mux.HandleFunc("PATCH /api/v1/admin/dishes/availability", api.protected(true, api.setAvailability))
	mux.HandleFunc("POST /api/v1/admin/dishes/{id}/photos", api.protected(true, api.uploadPhoto))
	mux.HandleFunc("DELETE /api/v1/admin/dishes/{id}/photos/{photoId}", api.protected(true, api.deletePhoto))
	api.registerStorefront(mux)
}

type category struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sortOrder"`
	Published bool   `json:"published"`
}

type dish struct {
	ID string `json:"id"`
	dishFields
	Photos               []photo `json:"photos"`
	OriginalPriceKopecks *int64  `json:"originalPriceKopecks,omitempty"`
}

type dishFields struct {
	CategoryID           string   `json:"categoryId"`
	Name                 string   `json:"name"`
	Composition          string   `json:"composition"`
	WeightGrams          *int     `json:"weightGrams"`
	Quantity             *int     `json:"quantity"`
	Calories             *float64 `json:"calories"`
	ProteinGrams         *float64 `json:"proteinGrams"`
	FatGrams             *float64 `json:"fatGrams"`
	CarbohydrateGrams    *float64 `json:"carbohydrateGrams"`
	Allergens            []string `json:"allergens"`
	Tags                 []string `json:"tags"`
	PriceKopecks         int64    `json:"priceKopecks"`
	DiscountPriceKopecks *int64   `json:"discountPriceKopecks,omitempty"`
	SortOrder            int      `json:"sortOrder"`
	Published            bool     `json:"published"`
	Available            bool     `json:"available"`
}

type photo struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	ThumbnailURL string `json:"thumbnailUrl"`
	SortOrder    int    `json:"sortOrder"`
}

type menu struct {
	Categories []category `json:"categories"`
	Dishes     []dish     `json:"dishes"`
}

const categoryColumns = "id::text, name, sort_order, published"

const dishBaseColumns = `id::text, category_id::text, name, composition, weight_grams, quantity,
	calories, protein_grams, fat_grams, carbohydrate_grams, allergens, tags, price_kopecks, sort_order, published, available, `

const dishPhotoColumn = `, COALESCE((SELECT jsonb_agg(jsonb_build_object('id', p.id, 'url', '/media/' || p.original_path,
		'thumbnailUrl', '/media/' || p.thumbnail_path, 'sortOrder', p.sort_order) ORDER BY p.sort_order, p.id)
		FROM menu_photos p WHERE p.item_id = menu_items.id), '[]'::jsonb)`

// Match the payable price used in order quotes. PostgreSQL LEAST ignores NULL.
const effectiveMenuDiscount = `LEAST(discount_price_kopecks, CASE
	WHEN promotion_starts_at <= statement_timestamp() AND statement_timestamp() < promotion_ends_at
	THEN LEAST(promotion_price_kopecks, price_kopecks) END)`

const dishColumns = dishBaseColumns + `discount_price_kopecks` + dishPhotoColumn
const publicDishColumns = dishBaseColumns + effectiveMenuDiscount + dishPhotoColumn

func (value *category) scan(row pgx.Row) error {
	return row.Scan(&value.ID, &value.Name, &value.SortOrder, &value.Published)
}

func (value *dish) scan(row pgx.Row) error {
	return row.Scan(&value.ID, &value.CategoryID, &value.Name, &value.Composition, &value.WeightGrams, &value.Quantity,
		&value.Calories, &value.ProteinGrams, &value.FatGrams, &value.CarbohydrateGrams, &value.Allergens,
		&value.Tags, &value.PriceKopecks, &value.SortOrder, &value.Published, &value.Available, &value.DiscountPriceKopecks, &value.Photos)
}

func (api catalogAPI) publicMenu(w http.ResponseWriter, r *http.Request) {
	api.readMenu(w, r, true)
}

func (api catalogAPI) adminCatalog(w http.ResponseWriter, r *http.Request, _ adminSession) {
	api.readMenu(w, r, false)
}

func (api catalogAPI) readMenu(w http.ResponseWriter, r *http.Request, public bool) {
	result := menu{Categories: []category{}, Dishes: []dish{}}
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		categoryWhere, dishWhere, columns := "", "", dishColumns
		if public {
			categoryWhere = " WHERE published"
			dishWhere = " WHERE published AND category_id IN (SELECT id FROM menu_categories WHERE published)"
			columns = publicDishColumns
		}
		rows, err := tx.Query(ctx, "SELECT "+categoryColumns+" FROM menu_categories"+categoryWhere+" ORDER BY sort_order, name, id")
		if err != nil {
			return err
		}
		result.Categories, err = pgx.AppendRows(result.Categories, rows, func(row pgx.CollectableRow) (category, error) {
			var value category
			err := value.scan(row)
			return value, err
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, "SELECT "+columns+" FROM menu_items"+dishWhere+" ORDER BY sort_order, name, id")
		if err != nil {
			return err
		}
		result.Dishes, err = pgx.AppendRows(result.Dishes, rows, func(row pgx.CollectableRow) (dish, error) {
			var value dish
			err := value.scan(row)
			if public && value.DiscountPriceKopecks != nil {
				if *value.DiscountPriceKopecks < value.PriceKopecks {
					original := value.PriceKopecks
					value.OriginalPriceKopecks = &original
				}
				value.PriceKopecks = *value.DiscountPriceKopecks
			}
			return value, err
		})
		return err
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type catalogError struct {
	Status  int    `json:"-"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func (err catalogError) Error() string { return err.Message }

func apiError(w http.ResponseWriter, status int, message, field string) {
	writeJSON(w, status, catalogError{Message: message, Field: field})
}

func handleCatalogError(w http.ResponseWriter, err error) {
	var problem catalogError
	if errors.As(err, &problem) {
		apiError(w, problem.Status, problem.Message, problem.Field)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		apiError(w, http.StatusNotFound, "Запись не найдена.", "")
		return
	}
	slog.Error("catalog request failed", "error", err)
	apiError(w, http.StatusInternalServerError, "Не удалось выполнить запрос.", "")
}

var catalogID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func checkPathID(w http.ResponseWriter, value, field string) bool {
	if !catalogID.MatchString(value) {
		apiError(w, http.StatusBadRequest, "Некорректный идентификатор.", field)
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		apiError(w, http.StatusUnsupportedMediaType, "Ожидается запрос в формате JSON.", "")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		decodeError(w, err)
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		decodeError(w, err)
		return false
	}
	return true
}

func decodeError(w http.ResponseWriter, err error) {
	var overLimit *http.MaxBytesError
	if errors.As(err, &overLimit) {
		apiError(w, http.StatusRequestEntityTooLarge, "Запрос слишком большой.", "")
		return
	}
	var invalidType *json.UnmarshalTypeError
	if errors.As(err, &invalidType) {
		apiError(w, http.StatusBadRequest, "Проверьте значение поля.", invalidType.Field)
		return
	}
	apiError(w, http.StatusBadRequest, "Не удалось прочитать данные запроса.", "")
}

func recordAudit(ctx context.Context, tx pgx.Tx, session adminSession, entity, id, action string, before, after any) error {
	var beforeJSON, afterJSON []byte
	var err error
	if before != nil {
		beforeJSON, err = json.Marshal(before)
		if err != nil {
			return err
		}
	}
	if after != nil {
		afterJSON, err = json.Marshal(after)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO menu_audit (admin_id, entity_type, entity_id, action, before_state, after_state)
		VALUES ($1, $2, $3, $4, $5, $6)`, session.adminID, entity, id, action, beforeJSON, afterJSON)
	return err
}
