-- Original pilot tuples from ToroToro v0.7.1 and the CI checkout fixture.
-- Imported rows have no admin history. Never match on a dish or category name alone.
DO $cleanup$
DECLARE
    affected_categories uuid[];
BEGIN
    LOCK TABLE menu_categories, menu_items, menu_photos IN SHARE ROW EXCLUSIVE MODE;
    WITH pilot(category_name, dish_name, composition, price_kopecks) AS (VALUES
        ('Холодные роллы', 'Беконатор', 'Рис, сливочный сыр, бекон, соус унаги, зелёный лук, лук фри.', 35000),
        ('Холодные роллы', 'Волна', 'Нори, сливочный сыр, тигровая креветка, огурец, сливочный соус, унаги, масаго.', 38000),
        ('Холодные роллы', 'Дракон', 'Нори, сливочный сыр, копчёный угорь, огурец, соус унаги, кунжут.', 45000),
        ('Холодные роллы', 'Канада', 'Нори, сливочный сыр, угорь, лосось, огурец, унаги, кунжут.', 49000),
        ('Холодные роллы', 'Каппа Маки', 'Огурец, нори, рис.', 14900),
        ('Холодные роллы', 'КаппаЧиззи', 'Рис, нори, творожный сыр, огурец.', 19900),
        ('Холодные роллы', 'Кунсэй', 'Нори, сливочный сыр, лосось, помидор, кунжут, соус кимчи.', 34000),
        ('Холодные роллы', 'Маки с креветкой', 'Нори, тигровая креветка, огурец.', 26000),
        ('Холодные роллы', 'Торолайт', 'Рис, сливочный сыр, лосось, икра масаго, огурец, кунжутный соус.', 38000),
        ('Холодные роллы', 'Филадельфия', 'Описание требует проверки.', 49000),
        ('Холодные роллы', 'Чииззусс', 'Чеддер, сливочный сыр, тигровая креветка, унаги, масаго.', 35000),
        ('Холодные роллы', 'Лава с крабом', 'Нори, сливочный сыр, сурими, огурец, соус лава.', 32000),
        ('Горячие роллы', 'Hot Краб', 'Состав уточняется.', 31000),
        ('Горячие роллы', 'Блю-Чиз с креветкой', 'Состав уточняется.', 36000),
        ('Горячие роллы', 'Блю-Чиз с курицей', 'Состав уточняется.', 33000),
        ('Горячие роллы', 'Блю-Чиз с лососем', 'Состав уточняется.', 34000),
        ('Горячие роллы', 'Блю-Чиз с мидией', 'Состав уточняется.', 33000),
        ('Горячие роллы', 'Запечённый с креветкой', 'Состав уточняется.', 34000),
        ('Горячие роллы', 'Запечённый с курицей', 'Состав уточняется.', 31000),
        ('Горячие роллы', 'Запечённый с лососем', 'Состав уточняется.', 33000),
        ('Горячие роллы', 'Запечённый с угрём', 'Состав уточняется.', 33000),
        ('Горячие роллы', 'Сяке SMOK', 'Состав уточняется.', 32000),
        ('Роллы фри', 'BIG Эби кранч', 'Состав уточняется.', 45000),
        ('Роллы фри', 'Амэ темпура', 'Состав уточняется.', 33500),
        ('Роллы фри', 'Банкок', 'Состав уточняется.', 36000),
        ('Роллы фри', 'Лава темпура с креветкой', 'Состав уточняется.', 34500),
        ('Роллы фри', 'Лава темпура с лососем', 'Состав уточняется.', 34500),
        ('Роллы фри', 'Макута', 'Состав уточняется.', 38000),
        ('Роллы фри', 'Сакура', 'Состав уточняется.', 34000),
        ('Роллы фри', 'Тар-тар фри', 'Состав уточняется.', 38000),
        ('Роллы фри', 'Чикен темпура', 'Состав уточняется.', 32500),
        ('Роллы фри', 'Эби темпура', 'Состав уточняется.', 33500),
        ('Холодные блюда', 'Поке с креветкой', 'Состав уточняется.', 45000),
        ('Холодные блюда', 'Поке с лососем', 'Состав уточняется.', 45000),
        ('Холодные блюда', 'Цезарь с креветкой', 'Состав уточняется.', 38000),
        ('Холодные блюда', 'Цезарь с курицей', 'Состав уточняется.', 35000),
        ('Холодные блюда', 'Чука в ореховом соусе', 'Состав уточняется.', 25000),
        ('Тестовое меню CI', 'Ролл для проверки заказа', 'Рис и рыба', 12500)
    ), candidates AS (
        SELECT i.id
        FROM menu_items i
        JOIN menu_categories c ON c.id = i.category_id
        JOIN pilot p ON (c.name, i.name, i.composition, i.price_kopecks)
                     = (p.category_name, p.dish_name, p.composition, p.price_kopecks)
        WHERE c.name <> 'Супы' AND i.created_at = i.updated_at
          AND i.weight_grams IS NULL AND i.quantity IS NULL AND i.calories IS NULL
          AND i.protein_grams IS NULL AND i.fat_grams IS NULL AND i.carbohydrate_grams IS NULL
          AND i.allergens = '{}' AND i.tags = '{}' AND i.sort_order = 0
          AND i.discount_price_kopecks IS NULL AND i.promotion_price_kopecks IS NULL
          AND NOT EXISTS (SELECT 1 FROM menu_photos WHERE item_id = i.id)
          AND NOT EXISTS (SELECT 1 FROM menu_audit WHERE entity_id = i.id)
          AND NOT EXISTS (SELECT 1 FROM menu_items other
                          WHERE other.category_id = c.id AND other.name = i.name AND other.id <> i.id)
          AND NOT EXISTS (SELECT 1 FROM menu_categories other
                          WHERE other.name = c.name AND other.id <> c.id)
    ), removed AS (
        DELETE FROM menu_items i USING candidates
        WHERE i.id = candidates.id RETURNING i.*
    ), logged AS (
        INSERT INTO menu_audit (entity_type, entity_id, action, before_state)
        SELECT 'dish', id, 'pilot_cleanup', to_jsonb(removed) FROM removed
    )
    SELECT array_agg(DISTINCT category_id) INTO affected_categories FROM removed;

    -- A separate statement sees the remaining dishes, including unpublished ones.
    WITH removed AS (
        DELETE FROM menu_categories c
        WHERE c.id = ANY(affected_categories) AND c.name <> 'Супы'
          AND c.created_at = c.updated_at AND c.sort_order = 0
          AND NOT EXISTS (SELECT 1 FROM menu_items WHERE category_id = c.id)
          AND NOT EXISTS (SELECT 1 FROM menu_audit WHERE entity_id = c.id)
        RETURNING c.*
    )
    INSERT INTO menu_audit (entity_type, entity_id, action, before_state)
    SELECT 'category', id, 'pilot_cleanup', to_jsonb(removed) FROM removed;
END
$cleanup$;
