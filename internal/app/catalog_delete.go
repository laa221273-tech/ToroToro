package app

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (api catalogAPI) deleteCategory(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("id")
	if !checkPathID(w, id, "id") {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var before category
		if err := before.scan(tx.QueryRow(ctx, "DELETE FROM menu_categories WHERE id = $1 RETURNING "+categoryColumns, id)); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "category", before.ID, "delete", before, nil)
	})
	if err != nil {
		// The foreign key also covers unpublished dishes and concurrent inserts.
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) && dbErr.Code == "23503" && dbErr.ConstraintName == "menu_items_category_id_fkey" {
			writeJSON(w, http.StatusConflict, map[string]string{
				"code":    "category_not_empty",
				"message": "Сначала перенесите в другую категорию или удалите все блюда, включая неопубликованные.",
			})
			return
		}
		handleCatalogError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api catalogAPI) deleteDish(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("id")
	if !checkPathID(w, id, "id") {
		return
	}
	ctx := r.Context()
	var before dish
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		// Uploads lock the same row. Read photos in the next statement so its
		// snapshot includes any upload that committed while we waited.
		if err := tx.QueryRow(ctx, "SELECT id::text FROM menu_items WHERE id = $1 FOR UPDATE", id).Scan(&id); err != nil {
			return err
		}
		if err := before.scan(tx.QueryRow(ctx, "DELETE FROM menu_items WHERE id = $1 RETURNING "+dishColumns, id)); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "dish", before.ID, "delete", before, nil)
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	for _, p := range before.Photos {
		api.removePhotoFiles(strings.TrimPrefix(p.URL, "/media/"), strings.TrimPrefix(p.ThumbnailURL, "/media/"))
	}
	w.WriteHeader(http.StatusNoContent)
}
