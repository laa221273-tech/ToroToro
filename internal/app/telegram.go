package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"torotoro/internal/config"
)

type telegramSender struct {
	client                     *http.Client
	endpoint, chatID, adminURL string
}

// RunOrderNotifications is opt-in. The checkout transaction never contacts Telegram.
func RunOrderNotifications(ctx context.Context, db catalogDatabase, cfg config.Config) {
	if cfg.TelegramBotToken == "" && cfg.TelegramChatID == "" && cfg.TelegramAdminURL == "" {
		return
	}
	panel, err := url.Parse(cfg.TelegramAdminURL)
	if err != nil || panel.Scheme != "https" || panel.Host == "" || panel.User != nil ||
		panel.RawQuery != "" || panel.Fragment != "" || strings.TrimRight(panel.Path, "/") != "/admin" ||
		cfg.TelegramChatID == "" || cfg.TelegramBotToken == "" || strings.ContainsAny(cfg.TelegramBotToken, "/?#") {
		slog.Error("order notifications disabled: check Telegram configuration and HTTPS admin URL")
		return
	}
	panel.Path = "/admin/"
	sender := telegramSender{
		client:   &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		endpoint: "https://api.telegram.org/bot" + cfg.TelegramBotToken + "/sendMessage",
		chatID:   cfg.TelegramChatID, adminURL: panel.String(),
	}
	queue := notificationQueue{db: db, deliver: sender.send}
	for ctx.Err() == nil {
		processed, err := queue.processOne(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("order notification queue unavailable")
		}
		if processed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s telegramSender) send(ctx context.Context, number int64) notificationResult {
	body, _ := json.Marshal(map[string]string{"chat_id": s.chatID,
		"text": fmt.Sprintf("Новый заказ №%d\n%s?order=%d", number, s.adminURL, number)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return notificationResult{outcome: "request_error"}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return notificationResult{outcome: "transport_error"}
	}
	defer res.Body.Close()
	var response struct {
		OK         bool `json:"ok"`
		Parameters struct {
			RetryAfter int32 `json:"retry_after"`
		} `json:"parameters"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&response)
	if res.StatusCode == http.StatusOK && err == nil && response.OK {
		return notificationResult{delivered: true, outcome: "sent"}
	}
	return notificationResult{outcome: fmt.Sprintf("telegram_response_%d", res.StatusCode),
		retryAfter: time.Duration(response.Parameters.RetryAfter) * time.Second}
}
