// Package config читает настройки сервиса из переменных окружения.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config — настройки процесса.
type Config struct {
	Port          string
	DatabaseURL   string
	BotToken      string
	PublicURL     string
	WebhookSecret string
	AllowedIDs    map[int64]bool
	StaticDir     string
}

// Load читает окружение и проверяет обязательные значения.
func Load() (*Config, error) {
	c := &Config{
		Port:          env("PORT", "8080"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		BotToken:      os.Getenv("BOT_TOKEN"),
		PublicURL:     strings.TrimRight(os.Getenv("PUBLIC_URL"), "/"),
		WebhookSecret: os.Getenv("WEBHOOK_SECRET"),
		StaticDir:     env("STATIC_DIR", "./web/dist"),
	}
	var missing []string
	for name, v := range map[string]string{
		"DATABASE_URL": c.DatabaseURL, "BOT_TOKEN": c.BotToken, "WEBHOOK_SECRET": c.WebhookSecret,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, errors.New("не заданы переменные окружения: " + strings.Join(missing, ", "))
	}
	ids, err := ParseIDs(os.Getenv("ALLOWED_TELEGRAM_IDS"))
	if err != nil {
		return nil, err
	}
	c.AllowedIDs = ids
	return c, nil
}

// ParseIDs разбирает список Telegram ID через запятую.
func ParseIDs(s string) (map[int64]bool, error) {
	ids := map[int64]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ALLOWED_TELEGRAM_IDS: неверный идентификатор %q", part)
		}
		ids[id] = true
	}
	return ids, nil
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
