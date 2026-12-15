package migrations

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func checkPilotCleanup(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())

	var soupsID string
	if err := tx.QueryRow(ctx, "INSERT INTO menu_categories(name) VALUES ('Супы') RETURNING id::text").Scan(&soupsID); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO menu_categories(name) VALUES
			('Холодные роллы'), ('Горячие роллы'), ('Роллы фри'), ('Холодные блюда'), ('Тестовое меню CI'), ('Рабочее меню');
		INSERT INTO menu_items(category_id, name, composition, price_kopecks)
		SELECT c.id, f.dish, f.composition, f.price FROM (VALUES
			('Супы', 'Поке с лососем', 'Состав уточняется.', 45000),
			('Холодные роллы', 'Филадельфия', 'Описание требует проверки.', 49000),
			('Холодные роллы', 'Канада', 'Другая рецептура', 49000),
			('Горячие роллы', 'Hot Краб', 'Состав уточняется.', 31000),
			('Горячие роллы', 'Запечённый с курицей', 'Состав уточняется.', 33000),
			('Горячие роллы', 'Запечённый с угрём', 'Состав уточняется.', 33000),
			('Роллы фри', 'Сакура', 'Состав уточняется.', 34000),
			('Роллы фри', 'Сакура', 'Состав уточняется.', 34000),
			('Холодные блюда', 'Поке с лососем', 'Состав уточняется.', 45000),
			('Тестовое меню CI', 'Ролл для проверки заказа', 'Рис и рыба', 12500)
		) f(category, dish, composition, price) JOIN menu_categories c ON c.name = f.category;
		INSERT INTO menu_photos(item_id, original_path, thumbnail_path, content_type)
			SELECT id, 'example.png', 'mini.png', 'image/png' FROM menu_items WHERE name = 'Hot Краб';
		INSERT INTO menu_audit(entity_type, entity_id, action, after_state)
			SELECT 'dish', id, 'create', to_jsonb(i) FROM menu_items i WHERE name = 'Запечённый с угрём';`)
	if err != nil {
		t.Fatal(err)
	}

	sql, err := files.ReadFile("0013_remove_pilot_menu.sql")
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
		var preserved bool
		err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM menu_categories) = 5
				AND (SELECT count(*) FROM menu_items) = 7
				AND EXISTS (SELECT 1 FROM menu_categories c JOIN menu_items i ON i.category_id = c.id
					WHERE c.id=$1 AND c.name='Супы' AND i.name='Поке с лососем')
				AND NOT EXISTS (SELECT 1 FROM menu_categories WHERE name IN ('Холодные блюда','Тестовое меню CI'))
				AND NOT EXISTS (SELECT 1 FROM menu_items WHERE name='Филадельфия')
				AND (SELECT count(*) FROM menu_audit WHERE action='pilot_cleanup' AND before_state IS NOT NULL)=5
		`, soupsID).Scan(&preserved)
		if err != nil || !preserved {
			t.Fatalf("pilot cleanup pass %d: preserved=%t err=%v", attempt, preserved, err)
		}
	}
}
