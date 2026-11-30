package service

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/bytedance/gopkg/util/gopool"
)

type TelegramErrorSource string

const (
	TelegramErrorRelay       TelegramErrorSource = "relay"
	TelegramErrorChannelTest TelegramErrorSource = "channel_test"
	TelegramErrorPanic       TelegramErrorSource = "panic"
)

// TelegramOperationalError contains routing metadata only: never attach raw
// errors, request bodies, credentials or upstream addresses to operator alerts.
type TelegramOperationalError struct {
	Source     TelegramErrorSource
	ChannelID  int
	Model      string
	StatusCode int
	Endpoint   string
	RequestID  string
}

// NotifyTelegramOperationalError sends in the background to the configured
// DGAI_TELEGRAM_ADMIN_IDS; delivery failures are logged, not returned to clients.
func NotifyTelegramOperationalError(event TelegramOperationalError) {
	bot := activeTelegramBot
	if bot == nil || len(bot.adminChats) == 0 {
		return
	}
	gopool.Go(func() {
		if err := bot.sendOperationalAlert(event); err != nil {
			common.SysError(fmt.Sprintf("Telegram operational alert delivery failed: %v", err))
		}
	})
}

func (bot *telegramBot) sendOperationalAlert(event TelegramOperationalError) error {
	if event.Source == TelegramErrorRelay && event.StatusCode < 500 && event.StatusCode != 401 && event.StatusCode != 403 && event.StatusCode != 429 {
		return nil
	}
	key := fmt.Sprintf("telegram_operational:%s:%d", event.Source, event.ChannelID)
	allowed, err := CheckNotificationLimit(0, key)
	if err != nil || !allowed {
		return err
	}
	text := fmt.Sprintf("⚠️ DGAI: phát hiện lỗi\nNguồn: %s\nKênh: #%d\nMô hình: %s\nHTTP: %d\nEndpoint: %s\nRequest ID: %s\n\nLỗi lặp được giới hạn thông báo; xem nhật ký để biết đầy đủ chi tiết.",
		event.Source, event.ChannelID, event.Model, event.StatusCode, event.Endpoint, event.RequestID)
	var deliveryErr error
	for chatID := range bot.adminChats {
		if err := bot.sendMessage(chatID, text); err != nil {
			deliveryErr = errors.Join(deliveryErr, fmt.Errorf("chat %d: %w", chatID, err))
		}
	}
	return deliveryErr
}
