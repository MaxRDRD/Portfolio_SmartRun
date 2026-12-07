-- 1. Составной индекс для ленты, истории и 42-дневного пересчета тренировок пользователя
CREATE INDEX IF NOT EXISTS idx_workouts_user_date
    ON workouts (user_id, date DESC);

-- 2. Индексы поиска сессий и токенов сброса по хешу (UNIQUE(user_id, hash) не покрывает поиск только по hash!)
CREATE INDEX IF NOT EXISTS idx_sessions_refresh_hash
    ON sessions (refresh_hash);

CREATE INDEX IF NOT EXISTS idx_sessions_expires_at
    ON sessions (expires_at);

CREATE INDEX IF NOT EXISTS idx_password_resets_token_hash
    ON password_resets (token_hash);

-- 3. Индекс для перехвата зависших PROCESSING-задач Outbox (Lease Recovery) и ночной очистки
CREATE INDEX IF NOT EXISTS idx_outbox_events_processing
    ON outbox_events (scheduled_at)
    WHERE status = 'PROCESSING';

CREATE INDEX IF NOT EXISTS idx_outbox_events_published_at
    ON outbox_events (processed_at)
    WHERE status = 'PUBLISHED';

-- 4. Индекс для быстрой ночной очистки таблицы дедупликации (Retention Policy)
CREATE INDEX IF NOT EXISTS idx_processed_events_processed_at
    ON processed_events (processed_at);
