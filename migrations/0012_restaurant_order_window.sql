UPDATE restaurant_schedule
SET settings = settings || '{
    "orderWindow":{"open":"08:00","close":"22:00"},
    "preordersEnabled":true,
    "intervalMinutes":15,
    "intervalChange":{"from":"17:00","minutes":10}
}'::jsonb
WHERE singleton;
