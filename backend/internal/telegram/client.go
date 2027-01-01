// Package telegram — минимальный клиент Bot API и проверка подписи WebApp.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client — используемая часть Bot API; в тестах подменяется.
type Client interface {
	SendMessage(ctx context.Context, chatID int64, html string, kb Keyboard) error
	EditMessageText(ctx context.Context, chatID, messageID int64, html string, kb Keyboard) error
	AnswerCallbackQuery(ctx context.Context, id, text string) error
	SetWebhook(ctx context.Context, url string) error
	SetMyCommands(ctx context.Context, cmds []Command) error
}

// Update — входящее обновление.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

// User — отправитель.
type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

// Chat — чат сообщения.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// Message — сообщение. У старых сообщений в нажатиях кнопок текст может отсутствовать.
type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from"`
	Chat      Chat   `json:"chat"`
	Text      string `json:"text"`
}

// CallbackQuery — нажатие кнопки под сообщением.
type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

// Keyboard — строки кнопок под сообщением.
type Keyboard [][]Button

// Button — кнопка: либо callback_data, либо открытие WebApp.
type Button struct {
	Text   string  `json:"text"`
	Data   string  `json:"callback_data,omitempty"`
	WebApp *WebApp `json:"web_app,omitempty"`
}

// WebApp — адрес, который откроет кнопка.
type WebApp struct {
	URL string `json:"url"`
}

// Command — команда в меню бота.
type Command struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// APIError — Telegram ответил, но отказал. Сетевые сбои этим типом не оборачиваются.
type APIError struct {
	Method      string
	Code        int
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
}

// Temporary — сообщение точно не ушло и отправку стоит повторить.
func (e *APIError) Temporary() bool { return e.Code == http.StatusTooManyRequests || e.Code >= 500 }

// HTTPClient — клиент Bot API поверх net/http.
type HTTPClient struct {
	BaseURL string
	token   string
	http    *http.Client
}

// NewClient создаёт клиент с токеном бота.
func NewClient(token string) *HTTPClient {
	return &HTTPClient{BaseURL: "https://api.telegram.org", token: token, http: &http.Client{Timeout: 10 * time.Second}}
}

func (c *HTTPClient) call(ctx context.Context, method string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/bot"+c.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return c.safe(method, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return c.safe(method, err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	decErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	switch {
	case resp.StatusCode != http.StatusOK:
		return &APIError{Method: method, Code: resp.StatusCode, Description: out.Description}
	case decErr != nil:
		return fmt.Errorf("telegram %s: неразборчивый ответ: %w", method, decErr)
	case !out.OK:
		return &APIError{Method: method, Code: out.ErrorCode, Description: out.Description}
	}
	return nil
}

// safe убирает из ошибки адрес запроса: в нём токен бота.
func (c *HTTPClient) safe(method string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("telegram %s: %w", method, err)
}

type textMessage struct {
	ChatID      int64        `json:"chat_id"`
	MessageID   int64        `json:"message_id,omitempty"`
	Text        string       `json:"text"`
	ParseMode   string       `json:"parse_mode"`
	LinkPreview linkPreview  `json:"link_preview_options"`
	ReplyMarkup *replyMarkup `json:"reply_markup,omitempty"`
}

type linkPreview struct {
	Disabled bool `json:"is_disabled"`
}

type replyMarkup struct {
	InlineKeyboard Keyboard `json:"inline_keyboard"`
}

func newText(chatID, messageID int64, html string, kb Keyboard) textMessage {
	m := textMessage{ChatID: chatID, MessageID: messageID, Text: html, ParseMode: "HTML", LinkPreview: linkPreview{Disabled: true}}
	if len(kb) > 0 {
		m.ReplyMarkup = &replyMarkup{InlineKeyboard: kb}
	}
	return m
}

// SendMessage отправляет сообщение с разметкой HTML.
func (c *HTTPClient) SendMessage(ctx context.Context, chatID int64, html string, kb Keyboard) error {
	return c.call(ctx, "sendMessage", newText(chatID, 0, html, kb))
}

// EditMessageText заменяет текст сообщения; пустая клавиатура убирает кнопки.
func (c *HTTPClient) EditMessageText(ctx context.Context, chatID, messageID int64, html string, kb Keyboard) error {
	return c.call(ctx, "editMessageText", newText(chatID, messageID, html, kb))
}

// AnswerCallbackQuery подтверждает нажатие кнопки.
func (c *HTTPClient) AnswerCallbackQuery(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text})
}

// SetWebhook сообщает Telegram адрес вебхука.
func (c *HTTPClient) SetWebhook(ctx context.Context, url string) error {
	return c.call(ctx, "setWebhook", map[string]any{"url": url, "allowed_updates": []string{"message", "callback_query"}})
}

// SetMyCommands задаёт меню команд.
func (c *HTTPClient) SetMyCommands(ctx context.Context, cmds []Command) error {
	return c.call(ctx, "setMyCommands", map[string]any{"commands": cmds})
}
