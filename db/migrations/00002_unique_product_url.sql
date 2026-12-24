-- +goose Up
-- Older databases may lack ON DELETE CASCADE, so restate the foreign keys.
ALTER TABLE price_history
    DROP CONSTRAINT IF EXISTS price_history_product_id_fkey,
    ADD CONSTRAINT price_history_product_id_fkey
        FOREIGN KEY (product_id) REFERENCES products (id) ON DELETE CASCADE;

ALTER TABLE user_products
    DROP CONSTRAINT IF EXISTS user_products_user_id_fkey,
    DROP CONSTRAINT IF EXISTS user_products_product_id_fkey,
    ADD CONSTRAINT user_products_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    ADD CONSTRAINT user_products_product_id_fkey
        FOREIGN KEY (product_id) REFERENCES products (id) ON DELETE CASCADE;

-- Merge products that share a URL into the oldest one before making URL unique.
INSERT INTO user_products (user_id, product_id, added_at)
SELECT up.user_id, d.keep_id, min(up.added_at)
FROM user_products up
JOIN (SELECT id, min(id) OVER (PARTITION BY url) AS keep_id FROM products) d ON d.id = up.product_id
WHERE d.id <> d.keep_id
GROUP BY up.user_id, d.keep_id
ON CONFLICT (user_id, product_id) DO NOTHING;

UPDATE price_history ph
SET product_id = d.keep_id
FROM (SELECT id, min(id) OVER (PARTITION BY url) AS keep_id FROM products) d
WHERE ph.product_id = d.id AND d.id <> d.keep_id;

DELETE FROM products p
USING products kept
WHERE p.url = kept.url AND p.id > kept.id;

CREATE UNIQUE INDEX IF NOT EXISTS products_url_key ON products (url);
CREATE INDEX IF NOT EXISTS products_next_scrape_idx ON products (next_scrape);
CREATE INDEX IF NOT EXISTS price_history_product_id_idx ON price_history (product_id);
CREATE INDEX IF NOT EXISTS user_products_product_id_idx ON user_products (product_id);
