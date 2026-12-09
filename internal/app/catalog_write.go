package app

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	maxCatalogOrder = math.MaxInt32
	maxCatalogPrice = 1<<53 - 1
)

func (api catalogAPI) saveCategory(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		Name      string `json:"name"`
		SortOrder *int   `json:"sortOrder"`
		Published *bool  `json:"published"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	value := category{Name: strings.TrimSpace(input.Name)}
	if value.Name == "" || !validText(value.Name, 160) {
		apiError(w, http.StatusBadRequest, "Укажите название до 160 символов.", "name")
		return
	}
	if input.SortOrder == nil || *input.SortOrder < 0 || *input.SortOrder > maxCatalogOrder {
		apiError(w, http.StatusBadRequest, "Укажите целый неотрицательный порядок показа.", "sortOrder")
		return
	}
	if input.Published == nil {
		apiError(w, http.StatusBadRequest, "Укажите, опубликована ли категория.", "published")
		return
	}
	value.SortOrder, value.Published = *input.SortOrder, *input.Published
	id, status := r.PathValue("id"), http.StatusCreated
	if id != "" {
		if !checkPathID(w, id, "id") {
			return
		}
		status = http.StatusOK
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		if id == "" {
			if err := tx.QueryRow(ctx, `
				INSERT INTO menu_categories (name, sort_order, published) VALUES ($1, $2, $3)
				RETURNING id::text`, value.Name, value.SortOrder, value.Published).Scan(&value.ID); err != nil {
				return err
			}
			return recordAudit(ctx, tx, session, "category", value.ID, "create", nil, value)
		}
		var before category
		if err := before.scan(tx.QueryRow(ctx, "SELECT "+categoryColumns+" FROM menu_categories WHERE id = $1 FOR UPDATE", id)); err != nil {
			return err
		}
		value.ID = before.ID
		if _, err := tx.Exec(ctx, `
			UPDATE menu_categories SET name = $2, sort_order = $3, published = $4, updated_at = now()
			WHERE id = $1`, id, value.Name, value.SortOrder, value.Published); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "category", value.ID, "update", before, value)
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, status, value)
}

func (api catalogAPI) saveDish(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		dishFields
		Composition   *string         `json:"composition"`
		Allergens     *[]string       `json:"allergens"`
		Tags          *[]string       `json:"tags"`
		PriceKopecks  *int64          `json:"priceKopecks"`
		DiscountPrice json.RawMessage `json:"discountPriceKopecks"`
		SortOrder     *int            `json:"sortOrder"`
		Published     *bool           `json:"published"`
		Available     *bool           `json:"available"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.PriceKopecks == nil || *input.PriceKopecks < 0 || *input.PriceKopecks > maxCatalogPrice {
		apiError(w, http.StatusBadRequest, "Укажите допустимую неотрицательную цену в копейках.", "priceKopecks")
		return
	}
	if input.SortOrder == nil || *input.SortOrder < 0 || *input.SortOrder > maxCatalogOrder {
		apiError(w, http.StatusBadRequest, "Укажите целый неотрицательный порядок показа.", "sortOrder")
		return
	}
	if input.Published == nil {
		apiError(w, http.StatusBadRequest, "Укажите, опубликовано ли блюдо.", "published")
		return
	}
	if input.Available == nil {
		apiError(w, http.StatusBadRequest, "Укажите, есть ли блюдо в наличии.", "available")
		return
	}
	if input.Composition == nil {
		apiError(w, http.StatusBadRequest, "Укажите состав или оставьте поле пустым.", "composition")
		return
	}
	if input.Allergens == nil {
		apiError(w, http.StatusBadRequest, "Передайте список аллергенов.", "allergens")
		return
	}
	if input.Tags == nil {
		apiError(w, http.StatusBadRequest, "Передайте список меток.", "tags")
		return
	}
	value := dish{dishFields: input.dishFields}
	value.Composition, value.Allergens, value.Tags = *input.Composition, *input.Allergens, *input.Tags
	value.PriceKopecks, value.SortOrder = *input.PriceKopecks, *input.SortOrder
	value.Published, value.Available = *input.Published, *input.Available
	if input.DiscountPrice != nil {
		if err := json.Unmarshal(input.DiscountPrice, &value.DiscountPriceKopecks); err != nil {
			apiError(w, http.StatusBadRequest, "Укажите цену со скидкой в копейках.", "discountPriceKopecks")
			return
		}
	}
	discountError := catalogError{400, "Цена со скидкой должна быть от нуля до исходной цены.", "discountPriceKopecks"}
	if value.DiscountPriceKopecks != nil && (*value.DiscountPriceKopecks < 0 || *value.DiscountPriceKopecks > value.PriceKopecks) {
		handleCatalogError(w, discountError)
		return
	}
	if err := validateDish(&value); err != nil {
		handleCatalogError(w, err)
		return
	}
	id, status := r.PathValue("id"), http.StatusCreated
	if id != "" {
		if !checkPathID(w, id, "id") {
			return
		}
		status = http.StatusOK
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		args := []any{value.CategoryID, value.Name, value.Composition, value.WeightGrams, value.Quantity,
			value.Calories, value.ProteinGrams, value.FatGrams, value.CarbohydrateGrams, value.Allergens,
			value.Tags, value.PriceKopecks, value.SortOrder, value.Published, value.Available}
		if id == "" {
			if err := tx.QueryRow(ctx, `
				INSERT INTO menu_items (category_id, name, composition, weight_grams, quantity, calories, protein_grams,
					fat_grams, carbohydrate_grams, allergens, tags, price_kopecks, sort_order, published, available, discount_price_kopecks)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
				RETURNING id::text`, append(args, value.DiscountPriceKopecks)...).Scan(&id); err != nil {
				return err
			}
			if err := value.scan(tx.QueryRow(ctx, "SELECT "+dishColumns+" FROM menu_items WHERE id = $1", id)); err != nil {
				return err
			}
			return recordAudit(ctx, tx, session, "dish", id, "create", nil, value)
		}
		var before dish
		if err := before.scan(tx.QueryRow(ctx, "SELECT "+dishColumns+" FROM menu_items WHERE id = $1 FOR UPDATE", id)); err != nil {
			return err
		}
		if input.DiscountPrice == nil {
			value.DiscountPriceKopecks = before.DiscountPriceKopecks
			if value.DiscountPriceKopecks != nil && *value.DiscountPriceKopecks > value.PriceKopecks {
				return discountError
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE menu_items SET category_id = $1, name = $2, composition = $3, weight_grams = $4, quantity = $5,
				calories = $6, protein_grams = $7, fat_grams = $8, carbohydrate_grams = $9, allergens = $10, tags = $11,
				price_kopecks = $12, sort_order = $13, published = $14, available = $15, discount_price_kopecks = $16, updated_at = now() WHERE id = $17`,
			append(args, value.DiscountPriceKopecks, id)...); err != nil {
			return err
		}
		if err := value.scan(tx.QueryRow(ctx, "SELECT "+dishColumns+" FROM menu_items WHERE id = $1", id)); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "dish", id, "update", before, value)
	})
	if err != nil {
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) && dbErr.Code == "23503" && dbErr.ConstraintName == "menu_items_category_id_fkey" {
			apiError(w, http.StatusBadRequest, "Категория не найдена.", "categoryId")
			return
		}
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, status, value)
}

func validateDish(value *dish) error {
	if !catalogID.MatchString(value.CategoryID) {
		return catalogError{http.StatusBadRequest, "Выберите категорию.", "categoryId"}
	}
	value.Name = strings.TrimSpace(value.Name)
	if value.Name == "" || !validText(value.Name, 160) {
		return catalogError{http.StatusBadRequest, "Укажите название до 160 символов.", "name"}
	}
	if !validText(value.Composition, 4000) {
		return catalogError{http.StatusBadRequest, "Укажите состав до 4000 символов.", "composition"}
	}
	for _, field := range []struct {
		name  string
		value *int
	}{{"weightGrams", value.WeightGrams}, {"quantity", value.Quantity}} {
		if field.value != nil && (*field.value <= 0 || *field.value > math.MaxInt32) {
			return catalogError{http.StatusBadRequest, "Укажите положительное целое число.", field.name}
		}
	}
	for _, field := range []struct {
		name  string
		value *float64
	}{
		{"calories", value.Calories}, {"proteinGrams", value.ProteinGrams},
		{"fatGrams", value.FatGrams}, {"carbohydrateGrams", value.CarbohydrateGrams},
	} {
		if field.value != nil {
			number := *field.value
			cents := number * 100
			if number < 0 || number > 99999999.99 || math.Abs(cents-math.Round(cents)) > 0.00001 {
				return catalogError{http.StatusBadRequest, "Укажите допустимое число с точностью до двух знаков.", field.name}
			}
		}
	}
	for _, field := range []struct {
		name  string
		value *[]string
	}{{"allergens", &value.Allergens}, {"tags", &value.Tags}} {
		if len(*field.value) > 30 {
			return catalogError{http.StatusBadRequest, "Допускается до 30 значений.", field.name}
		}
		for i, entry := range *field.value {
			entry = strings.TrimSpace(entry)
			if entry == "" || !validText(entry, 100) {
				return catalogError{http.StatusBadRequest, "Укажите непустое значение до 100 символов.", field.name}
			}
			(*field.value)[i] = entry
		}
	}
	return nil
}

func validText(value string, length int) bool {
	return !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= length
}

func (api catalogAPI) setAvailability(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		DishIDs   []string `json:"dishIds"`
		Available *bool    `json:"available"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Available == nil {
		apiError(w, http.StatusBadRequest, "Укажите наличие блюд.", "available")
		return
	}
	if len(input.DishIDs) == 0 || len(input.DishIDs) > 100 {
		apiError(w, http.StatusBadRequest, "Выберите от 1 до 100 блюд.", "dishIds")
		return
	}
	seen := make(map[string]bool, len(input.DishIDs))
	for i, id := range input.DishIDs {
		id = strings.ToLower(id)
		if !catalogID.MatchString(id) || seen[id] {
			apiError(w, http.StatusBadRequest, "Укажите разные корректные идентификаторы блюд.", "dishIds")
			return
		}
		seen[id] = true
		input.DishIDs[i] = id
	}
	slices.Sort(input.DishIDs)
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		for _, id := range input.DishIDs {
			var before bool
			if err := tx.QueryRow(ctx, "SELECT available FROM menu_items WHERE id = $1 FOR UPDATE", id).Scan(&before); err != nil {
				return err
			}
			if before == *input.Available {
				continue
			}
			if _, err := tx.Exec(ctx, "UPDATE menu_items SET available = $2, updated_at = now() WHERE id = $1", id, *input.Available); err != nil {
				return err
			}
			if err := recordAudit(ctx, tx, session, "dish", id, "availability",
				map[string]bool{"available": before}, map[string]bool{"available": *input.Available}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
