package app

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type shiftAuditEntry struct {
	Action      string    `json:"action"`
	Actor       string    `json:"actor"`
	At          time.Time `json:"at"`
	OrderNumber *int64    `json:"orderNumber,omitempty"`
	Detail      string    `json:"detail"`
}

func (api orderAPI) audit(w http.ResponseWriter, r *http.Request, _ adminSession) {
	day, ok := readReportPeriod(w, r, false)
	if !ok {
		return
	}
	ctx := r.Context()
	entries := []shiftAuditEntry{}
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT action, actor, at, number, detail FROM (
				SELECT t.action, a.username AS actor, t.created_at AS at, t.order_number AS number, t.id,
					format('%s → %s коп.%s', t.old_fee_kopecks, t.new_fee_kopecks,
						CASE WHEN t.consent THEN ' · Согласовано с гостем: ' || t.reason ELSE '' END) AS detail
				FROM operations_tariff_audit t JOIN admin_accounts a ON a.id=t.admin_id
				WHERE t.created_at >= $1 AND t.created_at < $2
				UNION ALL
				SELECT 'order_status', COALESCE(a.username, CASE WHEN h.from_status IS NULL THEN 'Гость' ELSE 'Администратор' END),
					h.created_at, h.order_number, h.id, concat_ws(' → ', h.from_status, h.to_status)
				FROM guest_order_history h LEFT JOIN admin_accounts a ON a.id=h.admin_id
				WHERE h.created_at >= $1 AND h.created_at < $2
				UNION ALL
				SELECT c.action, c.actor, c.created_at, c.order_number, c.id,
					concat_ws(' · ',
						CASE c.reason WHEN 'purpose_ended' THEN 'Цель обработки достигнута' ELSE 'Согласие отозвано' END,
						'Основание: ' || to_char(c.effective_at AT TIME ZONE 'Asia/Tomsk', 'DD.MM.YYYY HH24:MI:SS'),
						'Срок: ' || to_char(c.erase_by AT TIME ZONE 'Asia/Tomsk', 'DD.MM.YYYY HH24:MI:SS'),
						CASE WHEN c.action IN ('contact_erased_manual', 'contact_erased_automatic')
							THEN 'Уничтожены: ' || concat_ws(', ', CASE WHEN c.removed_name THEN 'имя' END,
								'телефон', CASE WHEN c.removed_address THEN 'адрес доставки' END) END)
				FROM guest_order_contact_audit c
				WHERE c.created_at >= $1 AND c.created_at < $2
				UNION ALL
				SELECT 'menu_price', COALESCE(a.username, 'Администратор'), m.created_at, NULL::bigint, m.id,
					concat_ws(' · ', m.after_state->>'name',
						CASE WHEN (m.before_state->>'priceKopecks') IS DISTINCT FROM (m.after_state->>'priceKopecks')
							THEN format('Цена: %s → %s коп.', m.before_state->>'priceKopecks', m.after_state->>'priceKopecks') END,
						CASE WHEN (m.before_state->>'discountPriceKopecks') IS DISTINCT FROM (m.after_state->>'discountPriceKopecks')
							THEN format('Цена со скидкой (коп.): %s → %s', COALESCE(m.before_state->>'discountPriceKopecks','—'), COALESCE(m.after_state->>'discountPriceKopecks','—')) END)
				FROM menu_audit m LEFT JOIN admin_accounts a ON a.id=m.admin_id
				WHERE m.created_at >= $1 AND m.created_at < $2 AND m.entity_type='dish'
				  AND m.before_state ? 'priceKopecks' AND m.after_state ? 'priceKopecks'
				  AND ((m.before_state->>'priceKopecks') IS DISTINCT FROM (m.after_state->>'priceKopecks')
				    OR (m.before_state->>'discountPriceKopecks') IS DISTINCT FROM (m.after_state->>'discountPriceKopecks'))
				UNION ALL
				SELECT m.entity_type || '_delete', COALESCE(a.username, 'Администратор'), m.created_at, NULL::bigint, m.id,
					COALESCE(m.before_state->>'name', m.entity_id::text)
				FROM menu_audit m LEFT JOIN admin_accounts a ON a.id=m.admin_id
				WHERE m.created_at >= $1 AND m.created_at < $2 AND m.action='delete' AND m.entity_type IN ('dish', 'category')
				UNION ALL
				SELECT m.entity_type, COALESCE(a.username, 'Администратор'), m.created_at, NULL::bigint, m.id,
					concat_ws(' · ',
						CASE m.action WHEN 'create' THEN 'Добавлено' WHEN 'update' THEN 'Изменено' WHEN 'delete' THEN 'Удалено' END,
						CASE m.entity_type
							WHEN 'storefront_content' THEN 'Сведения ресторана'
							WHEN 'storefront_banner' THEN COALESCE(m.after_state->>'title', m.before_state->>'title')
							WHEN 'storefront_promotion' THEN COALESCE(m.after_state->>'name', m.before_state->>'name') END,
						CASE WHEN m.entity_type='storefront_promotion'
							THEN format('Акционная цена (коп.): %s → %s', COALESCE(m.before_state->>'priceKopecks','—'), COALESCE(m.after_state->>'priceKopecks','—')) END)
				FROM menu_audit m LEFT JOIN admin_accounts a ON a.id=m.admin_id
				WHERE m.created_at >= $1 AND m.created_at < $2
				  AND m.entity_type IN ('storefront_content', 'storefront_banner', 'storefront_promotion')
			) entries ORDER BY at DESC, action, id DESC`, day.start.UTC(), day.end.UTC())
		if err != nil {
			return err
		}
		entries, err = pgx.AppendRows(entries, rows, func(row pgx.CollectableRow) (shiftAuditEntry, error) {
			var entry shiftAuditEntry
			err := row.Scan(&entry.Action, &entry.Actor, &entry.At, &entry.OrderNumber, &entry.Detail)
			return entry, err
		})
		return err
	})
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Entries []shiftAuditEntry `json:"entries"`
	}{entries})
}
