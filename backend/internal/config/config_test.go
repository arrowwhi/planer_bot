package config

import "testing"

func TestParseIDs(t *testing.T) {
	ids, err := ParseIDs(" 1001, 1002 ,,")
	if err != nil || len(ids) != 2 || !ids[1001] || !ids[1002] || ids[1003] {
		t.Errorf("%v %v", ids, err)
	}
	if ids, err := ParseIDs(""); err != nil || len(ids) != 0 {
		t.Errorf("пустой список: %v %v", ids, err)
	}
	if _, err := ParseIDs("1001,abc"); err == nil {
		t.Error("ждали ошибку")
	}
}

func TestLoad(t *testing.T) {
	for _, name := range []string{"PORT", "DATABASE_URL", "BOT_TOKEN", "WEBHOOK_SECRET", "PUBLIC_URL", "STATIC_DIR", "ALLOWED_TELEGRAM_IDS"} {
		t.Setenv(name, "")
	}
	if _, err := Load(); err == nil {
		t.Error("без обязательных переменных нужна ошибка")
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("BOT_TOKEN", "123456:TEST")
	t.Setenv("WEBHOOK_SECRET", "secret")
	t.Setenv("PUBLIC_URL", "https://planner.example/")
	c, err := Load()
	if err != nil || c.Port != "8080" || c.StaticDir != "./web/dist" || c.PublicURL != "https://planner.example" {
		t.Errorf("%+v %v", c, err)
	}
}
