-- +goose Up
-- Keep historical posts and reactions. Only this retired queue has no executor.
UPDATE roast_settings SET days = 0 WHERE days <> 0;
DELETE FROM ai_work WHERE kind = 'roast_refill';

-- +goose Down
-- Rolling back must not restart publication in any chat.
SELECT 1;
