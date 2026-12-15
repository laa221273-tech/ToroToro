package app

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type promotion struct {
	ItemID       string    `json:"itemId"`
	PriceKopecks int64     `json:"priceKopecks"`
	StartsAt     time.Time `json:"startsAt"`
	EndsAt       time.Time `json:"endsAt"`
}

type promotionAudit struct {
	promotion
	Name string `json:"name"`
}

func (api catalogAPI) listPromotions(w http.ResponseWriter, r *http.Request, _ adminSession) {
	ctx := r.Context()
	promotions := []promotion{}
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, promotion_price_kopecks, promotion_starts_at, promotion_ends_at
			FROM menu_items WHERE promotion_price_kopecks IS NOT NULL ORDER BY name, id`)
		if err != nil {
			return err
		}
		promotions, err = pgx.AppendRows(promotions, rows, func(row pgx.CollectableRow) (promotion, error) {
			var value promotion
			err := row.Scan(&value.ItemID, &value.PriceKopecks, &value.StartsAt, &value.EndsAt)
			return value, err
		})
		return err
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Promotions []promotion `json:"promotions"`
	}{Promotions: promotions})
}

func (api catalogAPI) savePromotion(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("itemId")
	if !checkPathID(w, id, "itemId") {
		return
	}
	var input struct {
		PriceKopecks *int64     `json:"priceKopecks"`
		StartsAt     *time.Time `json:"startsAt"`
		EndsAt       *time.Time `json:"endsAt"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.PriceKopecks == nil || *input.PriceKopecks < 0 || *input.PriceKopecks > maxCatalogPrice {
		apiError(w, http.StatusBadRequest, "Укажите допустимую акционную цену в копейках.", "priceKopecks")
		return
	}
	if input.StartsAt == nil || input.EndsAt == nil {
		apiError(w, http.StatusBadRequest, "Укажите начало и конец акции.", "")
		return
	}
	if !validateStorefrontPeriod(w, input.StartsAt, input.EndsAt) {
		return
	}
	value := promotion{
		ItemID: id, PriceKopecks: *input.PriceKopecks, StartsAt: *input.StartsAt, EndsAt: *input.EndsAt,
	}
	api.changePromotion(w, r, session, id, &value)
}

func (api catalogAPI) deletePromotion(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("itemId")
	if !checkPathID(w, id, "itemId") {
		return
	}
	api.changePromotion(w, r, session, id, nil)
}

func (api catalogAPI) changePromotion(w http.ResponseWriter, r *http.Request, session adminSession, id string, value *promotion) {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var actualID, name string
		var basePrice int64
		var previousPrice *int64
		var startsAt, endsAt *time.Time
		// Updating the dish row serializes this change with an order's price snapshot.
		if err := tx.QueryRow(ctx, `
			SELECT id::text, name, price_kopecks, promotion_price_kopecks, promotion_starts_at, promotion_ends_at
			FROM menu_items WHERE id=$1 FOR UPDATE`, id).
			Scan(&actualID, &name, &basePrice, &previousPrice, &startsAt, &endsAt); err != nil {
			return err
		}
		var before any
		if previousPrice != nil {
			before = promotionAudit{
				promotion: promotion{ItemID: actualID, PriceKopecks: *previousPrice, StartsAt: *startsAt, EndsAt: *endsAt},
				Name:      name,
			}
		}
		if value == nil {
			if before == nil {
				return pgx.ErrNoRows
			}
			if _, err := tx.Exec(ctx, `
				UPDATE menu_items SET promotion_price_kopecks=NULL, promotion_starts_at=NULL, promotion_ends_at=NULL
				WHERE id=$1`, id); err != nil {
				return err
			}
			return recordAudit(ctx, tx, session, "storefront_promotion", id, "delete", before, nil)
		}
		if value.PriceKopecks > basePrice {
			return catalogError{http.StatusBadRequest, "Акционная цена не может превышать обычную цену блюда.", "priceKopecks"}
		}
		value.ItemID = actualID
		if _, err := tx.Exec(ctx, `
			UPDATE menu_items SET promotion_price_kopecks=$2, promotion_starts_at=$3, promotion_ends_at=$4
			WHERE id=$1`, id, value.PriceKopecks, value.StartsAt, value.EndsAt); err != nil {
			return err
		}
		action := "create"
		if before != nil {
			action = "update"
		}
		return recordAudit(ctx, tx, session, "storefront_promotion", id, action, before, promotionAudit{promotion: *value, Name: name})
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
