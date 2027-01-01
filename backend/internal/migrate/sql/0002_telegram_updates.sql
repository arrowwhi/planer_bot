-- Принятые обновления Telegram: повторная доставка того же обновления пропускается.
CREATE TABLE telegram_updates (
    update_id   bigint PRIMARY KEY,
    received_at timestamptz NOT NULL
);
