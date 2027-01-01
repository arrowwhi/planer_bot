CREATE TABLE users (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    telegram_id            bigint NOT NULL UNIQUE,
    first_name             text NOT NULL DEFAULT '',
    username               text,
    timezone               text NOT NULL DEFAULT 'Europe/Moscow',
    default_remind_minutes int DEFAULT 10,
    timer_reminder_hours   int DEFAULT 3,
    morning_enabled        boolean NOT NULL DEFAULT true,
    morning_time           text NOT NULL DEFAULT '09:00',
    evening_enabled        boolean NOT NULL DEFAULT true,
    evening_time           text NOT NULL DEFAULT '21:00',
    created_at             timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);
CREATE INDEX api_tokens_user_idx ON api_tokens (user_id);

CREATE TABLE tasks (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title            text NOT NULL,
    date             date,
    origin_date      date,
    time             text,
    duration_minutes bigint,
    remind_mode      text NOT NULL DEFAULT 'default',
    remind_minutes   int,
    tags             text[] NOT NULL DEFAULT '{}',
    status           text NOT NULL DEFAULT 'open',
    completed_at     timestamptz,
    snoozed_until    timestamptz,
    deleted_at       timestamptz,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    seq              bigint GENERATED ALWAYS AS IDENTITY -- порядок создания: моменты хранятся с точностью до секунды
);
CREATE INDEX tasks_user_date_idx ON tasks (user_id, date) WHERE deleted_at IS NULL;

CREATE TABLE recurring (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title          text NOT NULL,
    weekdays       int[] NOT NULL DEFAULT '{}',
    time           text,
    remind_mode    text NOT NULL DEFAULT 'default',
    remind_minutes int,
    tags           text[] NOT NULL DEFAULT '{}',
    note           text NOT NULL DEFAULT '',
    snoozed_until  timestamptz,
    deleted_at     timestamptz,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    seq            bigint GENERATED ALWAYS AS IDENTITY
);
CREATE INDEX recurring_user_idx ON recurring (user_id);

-- Подходы-галочки. Подходы с таймером — это завершённые занятия с recurring_id.
CREATE TABLE recurring_entries (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    recurring_id uuid NOT NULL REFERENCES recurring (id) ON DELETE CASCADE,
    date         date NOT NULL,
    comment      text,
    created_at   timestamptz NOT NULL,
    seq          bigint GENERATED ALWAYS AS IDENTITY
);
CREATE INDEX recurring_entries_idx ON recurring_entries (user_id, recurring_id, date);

CREATE TABLE activities (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title        text NOT NULL,
    task_id      uuid REFERENCES tasks (id) ON DELETE SET NULL,
    recurring_id uuid REFERENCES recurring (id) ON DELETE SET NULL,
    tags         text[] NOT NULL DEFAULT '{}',
    state        text NOT NULL,
    finished_at  timestamptz,
    created_at   timestamptz NOT NULL,
    seq          bigint GENERATED ALWAYS AS IDENTITY
);
CREATE INDEX activities_user_state_idx ON activities (user_id, state);
CREATE INDEX activities_task_idx ON activities (task_id);
CREATE INDEX activities_recurring_idx ON activities (recurring_id);

CREATE TABLE segments (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    activity_id uuid NOT NULL REFERENCES activities (id) ON DELETE CASCADE,
    started_at  timestamptz NOT NULL,
    ended_at    timestamptz,
    comment     text,
    -- Равенство возможно, если таймер остановили в ту же секунду, что и запустили.
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE INDEX segments_user_start_idx ON segments (user_id, started_at);
CREATE INDEX segments_activity_idx ON segments (activity_id);
-- Одновременно идёт строго одно занятие.
CREATE UNIQUE INDEX segments_one_running_idx ON segments (user_id) WHERE ended_at IS NULL;

-- Журнал отправленных уведомлений: ключ занимается до отправки, поэтому повтор
-- после перезапуска невозможен.
CREATE TABLE notifications (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key     text NOT NULL,
    sent_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, key)
);
