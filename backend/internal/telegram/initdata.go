package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxInitDataAge — сколько действует initData.
const MaxInitDataAge = 24 * time.Hour

// ErrInitData — подпись, срок или содержимое initData неверны.
var ErrInitData = errors.New("неверные initData")

// VerifyInitData проверяет подпись и срок Telegram.WebApp.initData и возвращает пользователя.
func VerifyInitData(initData, botToken string, now time.Time) (*User, error) {
	values, err := url.ParseQuery(initData)
	if err != nil {
		return nil, ErrInitData
	}
	got, err := hex.DecodeString(values.Get("hash"))
	if err != nil || len(got) == 0 {
		return nil, ErrInitData
	}
	if !hmac.Equal(got, initDataHash(values, botToken)) {
		return nil, ErrInitData
	}
	ts, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil || now.Sub(time.Unix(ts, 0)) > MaxInitDataAge {
		return nil, ErrInitData
	}
	var u User
	if err := json.Unmarshal([]byte(values.Get("user")), &u); err != nil || u.ID == 0 {
		return nil, ErrInitData
	}
	return &u, nil
}

// SignInitData подписывает параметры так же, как Telegram; нужен тестам и локальной отладке.
func SignInitData(values url.Values, botToken string) string {
	values.Set("hash", hex.EncodeToString(initDataHash(values, botToken)))
	return values.Encode()
}

func initDataHash(values url.Values, botToken string) []byte {
	pairs := make([]string, 0, len(values))
	for k, vs := range values {
		if k == "hash" {
			continue
		}
		for _, v := range vs {
			pairs = append(pairs, k+"="+v)
		}
	}
	sort.Strings(pairs)
	secret := sum([]byte("WebAppData"), botToken)
	return sum(secret, strings.Join(pairs, "\n"))
}

func sum(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}
