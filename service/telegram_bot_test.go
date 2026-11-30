package service

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTelegramEnvOverrides(t *testing.T) {
	previousToken, previousEnabled := common.TelegramBotToken, common.TelegramOAuthEnabled
	previousSettings := *system_setting.GetTelegramSettings()
	t.Cleanup(func() {
		common.TelegramBotToken = previousToken
		common.TelegramOAuthEnabled = previousEnabled
		*system_setting.GetTelegramSettings() = previousSettings
	})
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:test")
	t.Setenv("TELEGRAM_CLIENT_ID", "9252852374")
	t.Setenv("TELEGRAM_CLIENT_SECRET", "test-secret")
	t.Setenv("TELEGRAM_OAUTH_ENABLED", "true")

	system_setting.ApplyTelegramEnvOverrides()

	assert.Equal(t, "123:test", common.TelegramBotToken)
	assert.True(t, common.TelegramOAuthEnabled)
	assert.Equal(t, "9252852374", system_setting.GetTelegramSettings().ClientID)
	assert.Equal(t, "test-secret", system_setting.GetTelegramSettings().ClientSecret)
	assert.NoError(t, oauth.TelegramConfigurationError())

	common.TelegramBotToken = "saved-token"
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	system_setting.ApplyTelegramEnvOverrides()
	assert.Equal(t, "saved-token", common.TelegramBotToken)
}

func TestNewTelegramBotRequiresTokenAndReadsSupportChat(t *testing.T) {
	previousToken := common.TelegramBotToken
	t.Cleanup(func() { common.TelegramBotToken = previousToken })

	common.TelegramBotToken = ""
	assert.Nil(t, newTelegramBot())

	common.TelegramBotToken = "123:test"
	t.Setenv("DGAI_TELEGRAM_SUPPORT_CHAT_ID", "-1001")
	t.Setenv("DGAI_TELEGRAM_SUPPORT_URL", "https://t.me/dgai_support")
	bot := newTelegramBot()
	require.NotNil(t, bot)
	assert.Equal(t, "123:test", bot.token)
	assert.Equal(t, int64(-1001), bot.supportChat)
	assert.Equal(t, "https://t.me/dgai_support", bot.supportURL)
}

func TestTelegramPrivateCommandsReply(t *testing.T) {
	previousAddress := system_setting.ServerAddress
	system_setting.ServerAddress = "https://dgai.io.vn"
	t.Cleanup(func() { system_setting.ServerAddress = previousAddress })

	var sentText string
	var sentMarkup json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/bottest-token/sendMessage" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Text        string          `json:"text"`
			ReplyMarkup json.RawMessage `json:"reply_markup"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &payload))
		sentText = payload.Text
		sentMarkup = payload.ReplyMarkup
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client()}
	message := &telegramMessage{Chat: telegramChat{ID: 42, Type: "private"}, From: &telegramUser{ID: 42}}

	require.NoError(t, bot.handlePrivateMessage(&telegramMessage{
		Chat: message.Chat, From: message.From, Text: "/start",
	}))
	assert.Contains(t, sentText, "DGAI API")
	assert.Contains(t, sentText, "Nạp tiền")

	require.NoError(t, bot.handlePrivateMessage(&telegramMessage{
		Chat: message.Chat, From: message.From, Text: "/topup",
	}))
	assert.Contains(t, sentText, "Nạp tiền")
	assert.Contains(t, string(sentMarkup), "$10")
}

func TestTelegramTopUpCallbackSendsQR(t *testing.T) {
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	user := &model.User{
		Username:   "tg-topup",
		Password:   "unused-password",
		Status:     common.UserStatusEnabled,
		TelegramId: "42",
		Group:      "default",
	}
	require.NoError(t, db.Create(user).Error)
	model.DB = db
	t.Cleanup(func() {
		model.DB = previousDB
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})

	previousDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	t.Cleanup(func() {
		operation_setting.GetGeneralSetting().QuotaDisplayType = previousDisplay
	})

	previousCreator := createVietQRTopUp
	t.Cleanup(func() { createVietQRTopUp = previousCreator })
	SetVietQRTopUpCreator(func(_ context.Context, userId int, amount int64) (*VietQRTopUpResult, error) {
		require.Equal(t, user.Id, userId)
		require.EqualValues(t, 10, amount)
		return &VietQRTopUpResult{
			TradeNo:       "VQR12345678",
			Amount:        10,
			PayMoney:      10,
			BonusQuota:    100000,
			CreditedQuota: 5100000,
			Memo:          "VQR-VIETQR-CONTENT",
			TransferMemo:  "DGAIVQR12345678",
			QRImageURL:    "https://img.vietqr.io/image/TPB-100-test.png",
			QRContent:     "DGAIVQR12345678",
			VNDAmount:     265000,
			BankCode:      "TPB",
			BankAccount:   "10006460824",
			AccountName:   "NGUYEN TRI DUNG",
		}, nil
	})

	var answered bool
	var photoBytes []byte
	var caption string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/bottest-token/answerCallbackQuery":
			answered = true
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case "/bottest-token/sendPhoto":
			require.NoError(t, r.ParseMultipartForm(4<<20))
			caption = r.FormValue("caption")
			file, _, err := r.FormFile("photo")
			require.NoError(t, err)
			defer file.Close()
			photoBytes, err = io.ReadAll(file)
			require.NoError(t, err)
			_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client()}
	err = bot.handleCallbackQuery(&telegramCallbackQuery{
		ID:   "cb1",
		From: &telegramUser{ID: 42},
		Message: &telegramMessage{
			MessageID: 1,
			Chat:      telegramChat{ID: 42, Type: "private"},
		},
		Data: "topup:10",
	})
	require.NoError(t, err)
	assert.True(t, answered)
	require.NotEmpty(t, photoBytes)
	assert.Equal(t, []byte{0x89, 'P', 'N', 'G'}, photoBytes[:4])
	assert.Contains(t, caption, "Nạp $10")
	assert.Contains(t, caption, "Nhận: <b>$10.20</b>")
	assert.Contains(t, caption, "+$0.20 thưởng")
	assert.Contains(t, caption, "265.000 ₫")
	assert.Contains(t, caption, "DGAIVQR12345678")
	assert.NotContains(t, caption, "VQR-VIETQR-CONTENT")
}

func TestModelPriceLine(t *testing.T) {
	tokenModel := model.Pricing{ModelName: "token-model", QuotaType: 0, ModelRatio: 1, CompletionRatio: 3}
	assert.Equal(t, "$2.00 in / $6.00 out / 1M", modelPriceLine(tokenModel, 1))

	requestModel := model.Pricing{ModelName: "request-model", QuotaType: 1, ModelPrice: 0.5}
	assert.Equal(t, "$0.50 / request", modelPriceLine(requestModel, 1))
	assert.Equal(t, "—", modelPriceLine(model.Pricing{}, 1))
}

func TestFormatVND(t *testing.T) {
	assert.Equal(t, "265.000", formatVND(265000))
	assert.Equal(t, "1.000.000", formatVND(1000000))
	assert.Equal(t, "999", formatVND(999))
}

func TestFormatModelStatusIncludesModelsWithoutTraffic(t *testing.T) {
	pricing := []model.Pricing{
		{ModelName: "active-model", ModelRatio: 1, CompletionRatio: 3, EnableGroup: []string{"default"}},
		{ModelName: "idle-model", ModelRatio: 0.5, CompletionRatio: 2, EnableGroup: []string{"all"}},
		{ModelName: "other-group", ModelRatio: 1, EnableGroup: []string{"vip"}},
	}
	filtered := filterPricingForGroup(pricing, "default")
	require.Len(t, filtered, 2)

	text := formatModelStatus(filtered, []perfmetrics.ModelSummary{{
		ModelName:    "active-model",
		RequestCount: 10,
		SuccessRate:  99,
		P50LatencyMs: 1000,
		AvgTps:       50,
	}}, "default", 1)

	assert.Contains(t, text, "2 model")
	assert.Contains(t, text, "active-model")
	assert.Contains(t, text, "✅ 99.00%")
	assert.Contains(t, text, "idle-model")
	assert.Contains(t, text, "Chưa có traffic")
	assert.NotContains(t, text, "other-group")
}

func TestTopUpBonusPercent(t *testing.T) {
	previousDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	previousPayment := *operation_setting.GetPaymentSetting()
	t.Cleanup(func() {
		operation_setting.GetGeneralSetting().QuotaDisplayType = previousDisplay
		*operation_setting.GetPaymentSetting() = previousPayment
	})
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	operation_setting.GetPaymentSetting().TopUpBonusTiers = []operation_setting.TopUpBonusTier{
		{MinAmountUSD: 10, Percent: 2},
		{MinAmountUSD: 20, Percent: 5},
		{MinAmountUSD: 50, Percent: 12},
		{MinAmountUSD: 100, Percent: 25},
	}
	assert.Equal(t, 2.0, topUpBonusPercent(10))
	assert.Equal(t, 5.0, topUpBonusPercent(20))
	assert.Equal(t, 12.0, topUpBonusPercent(50))
	assert.Equal(t, 25.0, topUpBonusPercent(100))
	assert.Equal(t, 0.0, topUpBonusPercent(5))
}

func TestPlanPriceLabelShowsVNDForUSDPlans(t *testing.T) {
	previousRate := setting.VietQRVNDRate
	setting.VietQRVNDRate = 26500
	t.Cleanup(func() { setting.VietQRVNDRate = previousRate })

	assert.Equal(t, "$10.00 (~265.000 ₫)", planPriceLabel(model.SubscriptionPlan{Title: "API CLAUDE", PriceAmount: 10, Currency: "USD"}))
	assert.Equal(t, "$1.00 (~26.500 ₫)", planPriceLabel(model.SubscriptionPlan{Title: "API CLAUDE", PriceAmount: 1, Currency: "usd"}))
	assert.Equal(t, "€10.00", planPriceLabel(model.SubscriptionPlan{Title: "Gói", PriceAmount: 10, Currency: "EUR"}))
}

func TestFormatPlanDetail(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = previousQuotaPerUnit })

	plan := model.SubscriptionPlan{
		Title:                   "Pro",
		Subtitle:                "For daily coding agents",
		PriceAmount:             20,
		Currency:                "USD",
		DurationUnit:            "month",
		DurationValue:           1,
		TotalAmount:             1500000,
		QuotaResetPeriod:        "custom",
		QuotaResetCustomSeconds: 86400,
		UpgradeGroup:            "vip",
	}
	plan.NormalizeDefaults()
	text := formatPlanDetail(plan)
	assert.Contains(t, text, "Pro")
	assert.Contains(t, text, "$20.00")
	assert.Contains(t, text, "1 tháng")
	assert.Contains(t, text, "Hạn mức/ngày: $3.00")
	assert.Contains(t, text, "Nâng nhóm")
	assert.Contains(t, text, "Dùng tiếp số dư")
}

func TestBuyPlanWithBalance(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousQuotaPerUnit := common.QuotaPerUnit
	previousRedis, previousMemoryCache := common.RedisEnabled, common.MemoryCacheEnabled
	previousDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.QuotaPerUnit = previousQuotaPerUnit
		common.RedisEnabled, common.MemoryCacheEnabled = previousRedis, previousMemoryCache
		operation_setting.GetGeneralSetting().QuotaDisplayType = previousDisplay
	})

	common.QuotaPerUnit = 500000
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.SubscriptionPlan{},
		&model.UserSubscription{},
		&model.SubscriptionOrder{},
		&model.Log{},
	))
	model.DB, model.LOG_DB = db, db
	t.Cleanup(func() {
		sqlDB, dbErr := db.DB()
		if dbErr == nil {
			_ = sqlDB.Close()
		}
	})
	user := &model.User{
		Username:   "tg-plan",
		Password:   "unused-password",
		Status:     common.UserStatusEnabled,
		TelegramId: "42",
		Group:      "default",
		Quota:      5_000_000,
	}
	require.NoError(t, db.Create(user).Error)
	plan := &model.SubscriptionPlan{
		Title:            "Pro",
		PriceAmount:      10,
		Currency:         "USD",
		DurationUnit:     "month",
		DurationValue:    1,
		Enabled:          true,
		TotalAmount:      5_000_000,
		QuotaResetPeriod: "never",
	}
	plan.NormalizeDefaults()
	require.NoError(t, db.Create(plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)

	var sentText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/bottest-token/sendMessage" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Text string `json:"text"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &payload))
		sentText = payload.Text
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client()}
	require.NoError(t, bot.buyPlan(42, &telegramUser{ID: 42}, plan.Id))
	assert.Contains(t, sentText, "Đã kích hoạt gói Pro")

	var storedUser model.User
	require.NoError(t, db.First(&storedUser, user.Id).Error)
	assert.Zero(t, storedUser.Quota)
	var count int64
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestModelStatusHidesInternalGroupName(t *testing.T) {
	pricing := []model.Pricing{
		{ModelName: "sol", ModelRatio: 1, CompletionRatio: 2, EnableGroup: []string{"plus"}},
	}
	text := formatModelStatus(pricing, nil, "plus", 3)
	assert.Contains(t, text, "nhóm <code>default</code>")
	assert.NotContains(t, text, "plus")
}

func TestPlanDetailHidesInternalGroupName(t *testing.T) {
	plan := model.SubscriptionPlan{
		Title:         "Pro",
		PriceAmount:   20,
		Currency:      "USD",
		DurationUnit:  "month",
		DurationValue: 1,
		UpgradeGroup:  "plus",
	}
	plan.NormalizeDefaults()
	text := formatPlanDetail(plan)
	assert.Contains(t, text, "<code>default</code>")
	assert.NotContains(t, text, "<code>plus</code>")
}

func TestEncodeAvatarJPEGRejectsInvalidData(t *testing.T) {
	_, err := encodeAvatarJPEG([]byte("not an image"))
	require.Error(t, err)
}

func TestReadAvatarSourceUsesExplicitPath(t *testing.T) {
	previous := system_setting.ServerAddress
	t.Cleanup(func() { system_setting.ServerAddress = previous })
	path := filepath.Join(t.TempDir(), "avatar.png")
	require.NoError(t, os.WriteFile(path, testPNG(t), 0o600))
	t.Setenv("DGAI_TELEGRAM_AVATAR_PATH", path)

	raw, source, err := readAvatarSource()
	require.NoError(t, err)
	assert.Equal(t, path, source)
	assert.NotEmpty(t, raw)
}

func TestReadAvatarSourceFetchesSiteLogo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logo.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG(t))
	}))
	defer server.Close()

	previous := system_setting.ServerAddress
	system_setting.ServerAddress = server.URL
	t.Cleanup(func() { system_setting.ServerAddress = previous })
	t.Setenv("DGAI_TELEGRAM_AVATAR_PATH", "")

	raw, source, err := readAvatarSource()
	require.NoError(t, err)
	assert.Equal(t, server.URL+"/logo.png", source)
	jpeg, err := encodeAvatarJPEG(raw)
	require.NoError(t, err)
	assert.Equal(t, []byte{0xFF, 0xD8}, jpeg[:2])
}

// testPNG renders the smallest useful PNG (a single pixel) so the avatar paths
// exercise real decoding instead of a stub.
func testPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	return buf.Bytes()
}

func TestTelegramShopGroupsPlansByFamily(t *testing.T) {
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.User{}))
	model.DB = db
	t.Cleanup(func() {
		model.DB = previousDB
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	payment := operation_setting.GetPaymentSetting()
	previousConfirmed, previousVersion := payment.ComplianceConfirmed, payment.ComplianceTermsVersion
	payment.ComplianceConfirmed = true
	payment.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() {
		payment.ComplianceConfirmed = previousConfirmed
		payment.ComplianceTermsVersion = previousVersion
	})
	for _, plan := range []model.SubscriptionPlan{
		{Title: "API CLAUDE - 10M Token", PriceAmount: 15.4, Currency: "USD", DurationUnit: "day", DurationValue: 1, Enabled: true},
		{Title: "API ChatGPT CODEX - 10M Token", PriceAmount: 16.96, Currency: "USD", DurationUnit: "day", DurationValue: 1, Enabled: true},
		{Title: "Gemini Pro 100M", PriceAmount: 35, Currency: "USD", DurationUnit: "day", DurationValue: 30, Enabled: true},
		{Title: "Gói ẩn", PriceAmount: 9, Currency: "USD", DurationUnit: "day", DurationValue: 1, Enabled: true},
	} {
		plan := plan
		require.NoError(t, db.Create(&plan).Error)
		if plan.Title == "Gói ẩn" {
			// The plan table defaults enabled to true, so the flag is set after
			// the insert instead of in the create struct.
			require.NoError(t, db.Model(&model.SubscriptionPlan{}).Where("id = ?", plan.Id).Update("enabled", false).Error)
		}
	}

	var sentText string
	var sentMarkup string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var payload struct {
			Text        string          `json:"text"`
			ReplyMarkup json.RawMessage `json:"reply_markup"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &payload))
		sentText = payload.Text
		sentMarkup = string(payload.ReplyMarkup)
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client()}
	from := &telegramUser{ID: 42}

	require.NoError(t, bot.showShopMenu(42, 1, from))
	assert.Contains(t, sentText, "3 sản phẩm")
	assert.NotContains(t, sentText, "Gói ẩn")
	assert.Contains(t, sentMarkup, `"shop:claude"`)
	assert.Contains(t, sentMarkup, `"shop:gpt"`)
	assert.Contains(t, sentMarkup, `"shop:gemini"`)
	assert.NotContains(t, sentMarkup, `"shop:other"`)

	require.NoError(t, bot.showShopCategory(42, 1, from, "claude"))
	assert.Contains(t, sentText, "API CLAUDE - 10M Token")
	assert.NotContains(t, sentText, "ChatGPT")
	assert.NotContains(t, sentMarkup, "ChatGPT")
}

func TestTelegramPlanCategoryKeywords(t *testing.T) {
	cases := map[string]string{
		"API CLAUDE - 500M Token":    "claude",
		"API ChatGPT CODEX - 100M":   "gpt",
		"API CODEX - 3M Token":       "gpt",
		"Gemini 2.5 Pro 100M":        "gemini",
		"Antigravity/Veo3 x20 Ultra": "other",
	}
	for title, want := range cases {
		assert.Equal(t, want, telegramPlanCategory(title), title)
	}
}

func TestSetTelegramAvatarUploadsAttachForm(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/logo.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(testPNG(t))
		case "/bottest-token/setMyProfilePhoto":
			require.NoError(t, r.ParseMultipartForm(4<<20))
			// Telegram reads "photo" as a JSON InputProfilePhoto whose photo field
			// points at the multipart attachment; a bare file field is a 400.
			var description struct {
				Type  string `json:"type"`
				Photo string `json:"photo"`
			}
			require.NoError(t, common.UnmarshalJsonStr(r.FormValue("photo"), &description))
			assert.Equal(t, "static", description.Type)
			assert.Equal(t, "attach://avatar.jpg", description.Photo)
			file, _, err := r.FormFile("avatar.jpg")
			require.NoError(t, err)
			defer file.Close()
			raw, err := io.ReadAll(file)
			require.NoError(t, err)
			assert.Equal(t, []byte{0xFF, 0xD8}, raw[:2])
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	previous := system_setting.ServerAddress
	system_setting.ServerAddress = server.URL
	t.Cleanup(func() { system_setting.ServerAddress = previous })
	t.Setenv("DGAI_TELEGRAM_AVATAR_PATH", "")

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client()}
	bot.setTelegramAvatar()
}

func TestParseTelegramCommand(t *testing.T) {
	command, args := parseTelegramCommand("  /ReDeEm@dgai_bot  CODE-123  ")
	assert.Equal(t, "redeem", command)
	assert.Equal(t, "CODE-123", args)
	command, args = parseTelegramCommand("hello")
	assert.Empty(t, command)
	assert.Empty(t, args)
}

func TestTelegramBotIgnoresAccountCommandsInGroups(t *testing.T) {
	bot := &telegramBot{supportChat: -1001}
	err := bot.handleUpdate(telegramUpdate{Message: &telegramMessage{
		Text: "/balance", Chat: telegramChat{ID: -1002, Type: "supergroup"},
		From: &telegramUser{ID: 42},
	}})
	require.NoError(t, err)
}

func TestTelegramSupportReplyIgnoresNonAdmin(t *testing.T) {
	sentMessage := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/bottest-token/getChatMember" {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"status":"member"}}`))
			return
		}
		sentMessage = true
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client(), supportChat: -1001}
	err := bot.handleSupportReply(&telegramMessage{
		From: &telegramUser{ID: 7}, Text: "forged reply",
		ReplyToMessage: &telegramMessage{Text: "[dgai-ticket:42]\nrequest", From: &telegramUser{IsBot: true}},
	})
	require.NoError(t, err)
	assert.False(t, sentMessage)
}

func TestTelegramSupportTicketUserAndAdminReply(t *testing.T) {
	validTicket := "[dgai-ticket:42:" + common.GenerateHMAC("42") + "]\nquestion"
	userID, ok := telegramSupportTicketUser(validTicket)
	require.True(t, ok)
	assert.EqualValues(t, 42, userID)
	_, ok = telegramSupportTicketUser("[dgai-ticket:42:forged]\nquestion")
	assert.False(t, ok)
	var sentTo int64
	var sentText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/bottest-token/getChatMember":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"status":"administrator"}}`))
		case "/bottest-token/sendMessage":
			var payload struct {
				ChatID int64  `json:"chat_id"`
				Text   string `json:"text"`
			}
			require.NoError(t, common.DecodeJson(r.Body, &payload))
			sentTo, sentText = payload.ChatID, payload.Text
			_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	bot := &telegramBot{token: "test-token", apiBaseURL: server.URL, client: server.Client(), supportChat: -1001}
	err := bot.handleSupportReply(&telegramMessage{
		Chat: telegramChat{ID: -1001, Type: "supergroup"},
		From: &telegramUser{ID: 7},
		Text: "Resolved",
		ReplyToMessage: &telegramMessage{
			Text: "[dgai-ticket:42:" + common.GenerateHMAC("42") + "]\nrequest",
			From: &telegramUser{IsBot: true},
		},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 42, sentTo)
	assert.Equal(t, "Phản hồi hỗ trợ:\nResolved", sentText)
}

type telegramAlertTransport func(*http.Request) (*http.Response, error)

func (transport telegramAlertTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func telegramOperationalAlertFixture(t *testing.T) (*telegramBot, *miniredis.Miniredis) {
	t.Helper()
	previousRedis, previousRDB := common.RedisEnabled, common.RDB
	previousCount, previousMinutes := constant.NotifyLimitCount, constant.NotificationLimitDurationMinute
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr(), MaxRetries: -1})
	common.RedisEnabled, common.RDB = true, client
	constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = 2, 10
	t.Cleanup(func() {
		require.NoError(t, client.Close())
		common.RedisEnabled, common.RDB = previousRedis, previousRDB
		constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = previousCount, previousMinutes
	})
	return &telegramBot{token: "alert-test-token", apiBaseURL: telegramAPIBaseURL, client: &http.Client{}, adminChats: map[int64]bool{7944667086: true}}, cache
}

func TestTelegramOperationalAlertDeliveryAndCooldown(t *testing.T) {
	bot, cache := telegramOperationalAlertFixture(t)
	var messages []struct {
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}
	bot.client.Transport = telegramAlertTransport(func(request *http.Request) (*http.Response, error) {
		var payload struct {
			ChatID int64  `json:"chat_id"`
			Text   string `json:"text"`
		}
		require.NoError(t, common.DecodeJson(request.Body, &payload))
		assert.Equal(t, "/botalert-test-token/sendMessage", request.URL.Path)
		messages = append(messages, payload)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"ok":true,"result":{}}`))}, nil
	})
	event := TelegramOperationalError{Source: TelegramErrorRelay, ChannelID: 28, Model: "gpt-image-2.6", StatusCode: 503, Endpoint: "/v1/images/generations", RequestID: "image-request-id"}
	for range 3 {
		require.NoError(t, bot.sendOperationalAlert(event))
	}
	require.Len(t, messages, 2)
	assert.EqualValues(t, 7944667086, messages[0].ChatID)
	assert.Contains(t, messages[0].Text, "Kênh: #28\nMô hình: gpt-image-2.6\nHTTP: 503\nEndpoint: /v1/images/generations\nRequest ID: image-request-id")
	assert.NotContains(t, messages[0].Text, bot.token)
	cache.FastForward(10 * time.Minute)
	require.NoError(t, bot.sendOperationalAlert(event))
	require.Len(t, messages, 3)
	event.ChannelID = 29
	require.NoError(t, bot.sendOperationalAlert(event))
	require.Len(t, messages, 4)
}

func TestTelegramOperationalAlertsIgnoreClientInputErrors(t *testing.T) {
	bot, _ := telegramOperationalAlertFixture(t)
	sent := 0
	bot.client.Transport = telegramAlertTransport(func(request *http.Request) (*http.Response, error) {
		sent++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"ok":true,"result":{}}`))}, nil
	})
	for _, test := range []struct {
		source TelegramErrorSource
		status int
		wants  bool
	}{
		{TelegramErrorRelay, 400, false},
		{TelegramErrorRelay, 404, false},
		{TelegramErrorRelay, 422, false},
		{TelegramErrorRelay, 401, true},
		{TelegramErrorRelay, 403, true},
		{TelegramErrorRelay, 429, true},
		{TelegramErrorRelay, 503, true},
		{TelegramErrorChannelTest, 400, true},
		{TelegramErrorChannelTest, 0, true},
		{TelegramErrorPanic, 500, true},
	} {
		before := sent
		require.NoError(t, bot.sendOperationalAlert(TelegramOperationalError{Source: test.source, ChannelID: test.status, StatusCode: test.status}))
		assert.Equal(t, test.wants, sent > before, "source=%s status=%d", test.source, test.status)
	}
}

func TestTelegramOperationalAlertFailureDoesNotSkipOtherRecipients(t *testing.T) {
	bot, _ := telegramOperationalAlertFixture(t)
	bot.adminChats[42] = true
	delivered := false
	bot.client.Transport = telegramAlertTransport(func(request *http.Request) (*http.Response, error) {
		var payload struct {
			ChatID int64 `json:"chat_id"`
		}
		require.NoError(t, common.DecodeJson(request.Body, &payload))
		if payload.ChatID == 42 {
			return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(bytes.NewBufferString("blocked"))}, nil
		}
		delivered = true
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"ok":true,"result":{}}`))}, nil
	})
	err := bot.sendOperationalAlert(TelegramOperationalError{Source: TelegramErrorPanic, StatusCode: 500})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "chat 42: Telegram sendMessage returned HTTP 403")
	assert.NotContains(t, err.Error(), bot.token)
	assert.True(t, delivered)
}
