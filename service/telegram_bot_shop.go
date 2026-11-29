package service

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// shopMaxProductsPerCategory bounds the keyboard so a long catalogue stays a
// single scrollable list instead of hitting Telegram's button limits.
const shopMaxProductsPerCategory = 30

type shopCategory struct {
	key   string
	label string
}

var shopCategories = []shopCategory{
	{"claude", "🟧 Claude"},
	{"gpt", "🟩 GPT"},
	{"gemini", "🟦 Gemini"},
	{"other", "📦 Khác"},
}

// telegramPlanCategory groups a plan into a product family. The plan has no
// category column, so the title is the only signal.
// shortcut: family comes from title keywords, add a category column when the
// catalogue needs groupings the title cannot express.
func telegramPlanCategory(title string) string {
	lower := strings.ToLower(title)
	switch {
	case strings.Contains(lower, "claude"):
		return "claude"
	case strings.Contains(lower, "gpt"), strings.Contains(lower, "codex"), strings.Contains(lower, "openai"):
		return "gpt"
	case strings.Contains(lower, "gemini"):
		return "gemini"
	default:
		return "other"
	}
}

func shopCategoryLabel(key string) string {
	for _, category := range shopCategories {
		if category.key == key {
			return category.label
		}
	}
	return "📦 Khác"
}

// telegramButtonLabel keeps a product title inside the button width Telegram
// renders without warping the keyboard.
func telegramButtonLabel(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= 60 {
		return string(runes)
	}
	return string(runes[:59]) + "…"
}

// planPriceLabel shows the plan price the way the buyer pays for it: the
// billing currency plus the VND figure the bank transfer carries.
func planPriceLabel(plan model.SubscriptionPlan) string {
	price := formatPlanPrice(plan)
	if currency := strings.ToUpper(strings.TrimSpace(plan.Currency)); currency != "" && currency != "USD" {
		return price
	}
	rate := setting.VietQRVNDRate
	if rate <= 0 {
		rate = 26500
	}
	vnd := int64(math.Round(plan.PriceAmount * rate))
	if vnd <= 0 {
		return price
	}
	return fmt.Sprintf("%s (~%s ₫)", price, formatVND(vnd))
}

func (bot *telegramBot) shopPlans() ([]model.SubscriptionPlan, error) {
	var plans []model.SubscriptionPlan
	if err := model.DB.Where("enabled = ?", true).Order("sort_order desc, id desc").Find(&plans).Error; err != nil {
		return nil, err
	}
	for i := range plans {
		plans[i].NormalizeDefaults()
	}
	return plans, nil
}

func (bot *telegramBot) shopBalance(from *telegramUser) (string, bool) {
	if user, err := bot.linkedUser(from); err == nil {
		if quota, err := model.GetUserQuota(user.Id, true); err == nil {
			return formatQuotaDisplay(quota), true
		}
	}
	return "—", false
}

func (bot *telegramBot) showShopMenu(chatID, messageID int64, from *telegramUser) error {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return bot.replaceCard(chatID, messageID, "🛒 <b>Mua hàng</b>\n\nTính năng mua hàng đang tạm tắt.", keyboard(
			[]telegramInlineKeyboardButton{callbackButton("🏠 Menu", "menu")},
		))
	}
	plans, err := bot.shopPlans()
	back := []telegramInlineKeyboardButton{callbackButton("🏠 Menu", "menu")}
	if err != nil || len(plans) == 0 {
		return bot.replaceCard(chatID, messageID, "🛒 <b>Mua hàng</b>\n\nChưa có sản phẩm nào đang bán.", keyboard(back))
	}
	counts := make(map[string]int, len(shopCategories))
	for _, plan := range plans {
		counts[telegramPlanCategory(plan.Title)]++
	}
	balance, linked := bot.shopBalance(from)
	var text strings.Builder
	fmt.Fprintf(&text, "🛒 <b>Mua hàng</b>\n%d sản phẩm đang bán. Chọn nhóm để xem chi tiết.\n", len(plans))
	text.WriteString("Thanh toán bằng số dư ví.\n")
	fmt.Fprintf(&text, "\n💰 Số dư: <b>%s</b>", balance)
	if !linked {
		text.WriteString("\n🔒 Liên kết Telegram để mua hàng.")
	}
	rows := make([][]telegramInlineKeyboardButton, 0, len(shopCategories)+3)
	for _, category := range shopCategories {
		if counts[category.key] == 0 {
			continue
		}
		rows = append(rows, []telegramInlineKeyboardButton{
			callbackButton(fmt.Sprintf("%s (%d)", category.label, counts[category.key]), "shop:"+category.key),
		})
	}
	rows = append(rows,
		[]telegramInlineKeyboardButton{callbackButton("📦 Đơn hàng của tôi", "orders"), callbackButton("📊 Model & giá", "models")},
		[]telegramInlineKeyboardButton{callbackButton("💳 Nạp tiền", "topup"), callbackButton("💰 Số dư", "balance")},
		[]telegramInlineKeyboardButton{callbackButton("🏠 Menu", "menu")},
	)
	return bot.replaceCard(chatID, messageID, text.String(), keyboard(rows...))
}

func (bot *telegramBot) showShopCategory(chatID, messageID int64, from *telegramUser, category string) error {
	plans, err := bot.shopPlans()
	if err != nil {
		return bot.sendCard(chatID, "Không đọc được danh sách sản phẩm. Vui lòng thử lại sau.", keyboard(
			[]telegramInlineKeyboardButton{callbackButton("🏠 Menu", "menu")},
		))
	}
	label := shopCategoryLabel(category)
	var text strings.Builder
	fmt.Fprintf(&text, "🛒 <b>%s</b>\nChọn sản phẩm để xem chi tiết.\n", label)
	rows := make([][]telegramInlineKeyboardButton, 0, shopMaxProductsPerCategory+2)
	shown := 0
	for _, plan := range plans {
		if telegramPlanCategory(plan.Title) != category {
			continue
		}
		if shown >= shopMaxProductsPerCategory {
			text.WriteString("\n… còn sản phẩm khác, xem đầy đủ trên website.")
			break
		}
		shown++
		fmt.Fprintf(&text, "\n<b>%s</b> — %s / %s\n", html.EscapeString(plan.Title), planPriceLabel(plan), formatPlanDuration(plan))
		if plan.Subtitle != "" {
			fmt.Fprintf(&text, "%s\n", html.EscapeString(plan.Subtitle))
		}
		rows = append(rows, []telegramInlineKeyboardButton{
			callbackButton(telegramButtonLabel(plan.Title), "plan:"+strconv.Itoa(plan.Id)),
		})
	}
	if shown == 0 {
		text.WriteString("\nChưa có sản phẩm trong nhóm này.")
	}
	balance, linked := bot.shopBalance(from)
	fmt.Fprintf(&text, "\n💰 Số dư: <b>%s</b>", balance)
	if !linked {
		text.WriteString("\n🔒 Liên kết Telegram để mua hàng.")
	}
	rows = append(rows,
		[]telegramInlineKeyboardButton{callbackButton("⬅️ Nhóm sản phẩm", "shop"), callbackButton("🏠 Menu", "menu")},
	)
	return bot.replaceCard(chatID, messageID, text.String(), keyboard(rows...))
}

func (bot *telegramBot) showMyOrders(chatID, messageID int64, from *telegramUser) error {
	user, err := bot.linkedUser(from)
	if err != nil {
		return bot.sendLinkPrompt(chatID)
	}
	var orders []model.SubscriptionOrder
	if err := model.DB.Where("user_id = ?", user.Id).Order("id desc").Limit(8).Find(&orders).Error; err != nil {
		return bot.sendCard(chatID, "Không đọc được đơn hàng. Vui lòng thử lại sau.", nil)
	}
	topUps, _, err := model.GetUserTopUps(user.Id, &common.PageInfo{Page: 1, PageSize: 5})
	if err != nil {
		return bot.sendCard(chatID, "Không đọc được đơn hàng. Vui lòng thử lại sau.", nil)
	}
	var text strings.Builder
	text.WriteString("📦 <b>Đơn hàng của tôi</b>\n")
	if len(orders) == 0 && len(topUps) == 0 {
		text.WriteString("\nChưa có đơn hàng nào.")
	}
	if len(orders) > 0 {
		text.WriteString("\n<b>Sản phẩm</b>\n")
		for _, order := range orders {
			title := fmt.Sprintf("Sản phẩm #%d", order.PlanId)
			if plan, err := model.GetSubscriptionPlanById(order.PlanId); err == nil && plan != nil {
				title = plan.Title
			}
			fmt.Fprintf(&text, "%s %s — <b>$%.2f</b> · %s\n", telegramOrderStatus(order.Status),
				html.EscapeString(telegramButtonLabel(title)), order.Money, formatOrderTime(order.CreateTime))
			if order.Status == common.TopUpStatusPending {
				fmt.Fprintf(&text, "<code>%s</code>\n", html.EscapeString(order.TradeNo))
			}
		}
	}
	if len(topUps) > 0 {
		text.WriteString("\n<b>Nạp tiền</b>\n")
		for _, topUp := range topUps {
			fmt.Fprintf(&text, "%s +$%.2f · %s\n", telegramOrderStatus(topUp.Status), topUp.Money, formatOrderTime(topUp.CreateTime))
		}
	}
	rows := [][]telegramInlineKeyboardButton{
		{callbackButton("🛒 Mua hàng", "shop"), callbackButton("💰 Số dư", "balance")},
		{callbackButton("📦 Gói đang dùng", "mysubs")},
		{callbackButton("🏠 Menu", "menu")},
	}
	return bot.replaceCard(chatID, messageID, text.String(), keyboard(rows...))
}

func telegramOrderStatus(status string) string {
	switch status {
	case common.TopUpStatusSuccess:
		return "✅"
	case common.TopUpStatusPending:
		return "⏳"
	default:
		return "❌"
	}
}

func formatOrderTime(unix int64) string {
	if unix <= 0 {
		return "—"
	}
	return time.Unix(unix, 0).Format("02/01/2006 15:04")
}
