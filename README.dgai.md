# dgai

Nền tảng bán API AI: gateway thống nhất trước nhiều nhà cung cấp upstream, tính
phí theo token, ví USD và nạp tiền.

Dự án dựa trên [new-api](https://github.com/QuantumNous/new-api) (AGPL-3.0). Phần
thay đổi của dgai: thương hiệu, tài liệu nội bộ, stack triển khai có HTTPS.

## Kiến trúc

```
khách ──HTTPS──▶ Caddy ──▶ dgai (Go, :3000) ──▶ upstream (Vilao, APIMaster, …)
                             │
                             ├── PostgreSQL  (dữ liệu)
                             └── Redis       (cache, hạn mức)
```

| Thành phần | Vai trò |
| --- | --- |
| `dgai` | Gateway: xác thực token, chọn channel, tính phí, ghi nhật ký |
| `caddy` | TLS, nén, header bảo mật; chuyển tiếp tới `dgai:3000` |
| `postgres` | Người dùng, token, hạn mức, nhật ký |
| `redis` | Cache hạn mức và channel, chia sẻ giữa các tiến trình |

Token Optimizer là upstream trung gian của kênh, không thay gateway tính phí.
Khi bật cho một kênh, cấu hình upstream trong `optimizer.json` giữ khóa nhà cung
cấp, còn kênh dùng URL `http://optimizer:8080/u/<tên>` và token nội bộ optimizer.
Để giữ nguyên kết quả tạo mới, đặt `cache_ttl_seconds: 0`: chỉ tái sử dụng kết nối
và chuyển tiếp nguyên request/usage, kể cả SSE và upload ảnh. Cache câu trả lời
là tùy chọn riêng; không bật cho tạo ảnh vì sẽ trả lại ảnh cũ cho yêu cầu lặp.

## Triển khai lên server

Ảnh production được build trên GitHub Actions và đẩy lên GHCR, nên server chỉ
cần kéo về — không cài Go/Bun.

### 1. Chuẩn bị DNS

Trỏ bản ghi `A` cho `@` (apex) và bản ghi `CNAME` cho `www` về apex. Mở port 80
và 443. Caddy sẽ tự xin chứng chỉ Let's Encrypt cho cả `DGAI_SITE_ADDRESS` và
`www.<DGAI_SITE_ADDRESS>`, rồi chuyển hướng `www` về apex.

### 2. Cài Docker trên server

```bash
curl -fsSL https://get.docker.com | sh
sudo usermod -aG docker "$USER"   # đăng nhập lại sau bước này
```

### 3. Lấy mã nguồn và cấu hình

```bash
git clone https://github.com/DungZG/dgai.git /opt/dgai
cd /opt/dgai
cp .env.dgai.example .env.dgai
```

Sửa `.env.dgai`:

| Biến | Ghi chú |
| --- | --- |
| `DGAI_IMAGE_REPO` | `<owner>/dgai`, khớp tên repo GHCR |
| `DGAI_SITE_ADDRESS` | Domain, không có `https://` |
| `DGAI_PUBLIC_URL` | `https://<domain>` |
| `DGAI_DB_PASSWORD` | `openssl rand -hex 24` |
| `DGAI_REDIS_PASSWORD` | `openssl rand -hex 24` |
| `DGAI_SESSION_SECRET` | `openssl rand -hex 32` |

Ảnh hiện được publish public tại `ghcr.io/dungzg/dgai:latest`, nên pull không
cần đăng nhập. Nếu sau này chuyển package sang private:

```bash
echo "$GHCR_TOKEN" | docker login ghcr.io -u <github-user> --password-stdin
```

### 4. Khởi động

```bash
docker compose -f docker-compose.prod.yml --env-file .env.dgai pull
docker compose -f docker-compose.prod.yml --env-file .env.dgai up -d
```

Mở `https://<domain>` và làm theo trình khởi tạo để tạo tài khoản quản trị.

### 5. Cập nhật phiên bản

Mỗi lần push lên `main`, GitHub Actions build ảnh mới với tag `latest` và tag
`<sha>`. Trên server:

```bash
git pull
docker compose -f docker-compose.prod.yml --env-file .env.dgai pull dgai
docker compose -f docker-compose.prod.yml --env-file .env.dgai up -d dgai
```

Ghim phiên bản bằng cách đặt `DGAI_IMAGE_TAG=<sha>` thay vì `latest`.

### 6. Sao lưu

```bash
./scripts/backup-dgai.sh
```

Ghi `pg_dump` nén vào `backups/`, giữ 14 ngày. Thêm vào cron:

```
0 3 * * * cd /opt/dgai && ./scripts/backup-dgai.sh >> /var/log/dgai-backup.log 2>&1
```

### 7. Kiểm tra sau khi lên

```bash
curl -s https://<domain>/api/status | head -c 200   # system_name phải là dgai
docker compose -f docker-compose.prod.yml ps        # tất cả healthy
```

Sau đó vào **Cài đặt hệ thống → Site & Branding**, đặt `ServerAddress` =
`https://<domain>` để link OAuth/VietQR sinh đúng.

## Triển khai cục bộ (phát triển)

Yêu cầu: Docker, Bun (build frontend trên máy host).

```bash
# 1. Cấu hình bí mật
cat > .env.dgai <<'EOF'
DGAI_DB_PASSWORD=<mật-khẩu-mạnh>
DGAI_REDIS_PASSWORD=<mật-khẩu-mạnh>
DGAI_SESSION_SECRET=<chuỗi-ngẫu-nhiên-32-byte>
DGAI_PUBLIC_URL=https://localhost
DGAI_SITE_ADDRESS=localhost
EOF

# 2. Build frontend (được nhúng vào binary qua //go:embed)
cd web && bun install --frozen-lockfile && bun run build && cd ..

# 3. Dựng stack
docker compose -f docker-compose.dgai.yml --env-file .env.dgai up -d --build
```

`Caddyfile.dgai` dùng `tls internal` (chứng chỉ tự ký) nên trình duyệt sẽ cảnh
báo. Dùng cho máy dev, không dùng cho khách.

## Cache prompt

Upstream tự cache phần đầu prompt lặp lại (system prompt, tài liệu, lịch sử hội
thoại). dgai tính phần đã cache với `CacheRatio` thấp hơn nhiều so với token mới.

| Model | CacheRatio | Giá token cache /1M |
| --- | --- | --- |
| `deepseek-v4.1-flash-1017` | 0.4 | $0.032 |
| `gemini-3.8-flash` | 0.125 | $0.0075 |
| `gpt-6-luna` | 0.75 | $0.0225 |

Đặt `CacheRatio` ở **Cài đặt hệ thống → Nhóm & Giá model**. Giá trị phải phản
ánh giá vốn cache của upstream (`cached_input_price` trong `/v1/models`), nếu
không sẽ bán lỗ phần cache.

Rule `channel_affinity_setting` giữ request của cùng người dùng trên một channel
trong 1 giờ (`dgai deepseek sticky`), để cache upstream không bị nguội do đổi
nhà cung cấp giữa các lượt.

## Nạp tiền

| Kênh | Trạng thái |
| --- | --- |
| Mã nạp (redemption code) | Bật sẵn, cộng số dư tức thì |
| Chuyển khoản + QR | `TopUpLink` trỏ tới ảnh VietQR; quản trị viên xác nhận tay |
| EPay / Stripe | Cần cấu hình merchant, xem **Cài đặt → Thanh toán** |

Mức nạp tối thiểu và các mức có sẵn đặt ở `MinTopUp` và
`payment_setting.amount_options`.

## Telegram bot

Bot dùng **API Token** lấy từ @BotFather (`/mybots` → chọn bot → **API Token**),
truyền qua `TELEGRAM_BOT_TOKEN` trong `.env.dgai`. Token này khác **Client ID /
Client Secret** của **Login Widget**; cặp OAuth dùng cho đăng nhập web
(`TELEGRAM_CLIENT_ID`, `TELEGRAM_CLIENT_SECRET`, `TELEGRAM_OAUTH_ENABLED=true`) và
redirect URL phải được đăng ký là `https://<domain>/oauth/telegram`.

Lệnh `/start` mở card chính với các nút bấm. `/topup` hiển thị các gói nạp kèm
ưu đãi theo bậc, tạo **ảnh QR PNG** ngay trong chat; đơn được SePay/VietQR cộng
số dư và thưởng tự động. `/plans` liệt kê gói đăng ký và mua bằng số dư ví;
`/balance` và `/redeem MÃ` yêu cầu tài khoản Telegram đã liên kết. `/models` báo
tỷ lệ thành công, độ trễ P50, tốc độ tok/s và giá USD/1M token. `/support nội
dung` gửi ticket vào nhóm hỗ trợ.

Đặt `DGAI_TELEGRAM_SUPPORT_CHAT_ID` và `DGAI_TELEGRAM_SUPPORT_URL` để chuyển ticket
vào nhóm; admin trả lời bằng cách reply trực tiếp ticket. Bot chỉ chạy ở master
node. Tạo group sau rồi điền ID âm của group vào biến chat ID.

Bot cũng gửi cảnh báo lỗi upstream (401/403/429/5xx), kiểm thử kênh thất bại và
panic tới các Telegram ID trong `DGAI_TELEGRAM_ADMIN_IDS`. Cảnh báo chỉ chứa kênh,
model, HTTP, endpoint và mã yêu cầu; không gửi prompt, API key hay nội dung lỗi
thô. Lỗi lặp được giới hạn theo `NOTIFY_LIMIT_COUNT` (mặc định 2) trong
`NOTIFICATION_LIMIT_DURATION_MINUTE` (mặc định 10 phút), riêng từng nguồn/kênh.
Người nhận phải mở chat với bot và bấm Start trước; chặn bot sẽ khiến gửi thất bại.
Bot trong gateway không thể báo khi chính gateway dừng; cấu hình Telegram trên
Uptime Kuma để nhận thông báo DOWN/UP. Kuma cùng VPS không thay thế giám sát từ
bên ngoài khi toàn bộ VPS hoặc mạng của VPS ngừng hoạt động.


## VietQR (chuyển khoản ngân hàng)

Bật ở **Cài đặt → Billing & Payment → VietQR**. Tài khoản nhận tiền hiện tại:
**TPBank · 10006460824 · NGUYEN TRI DUNG**.

| Cài đặt | Ý nghĩa |
| --- | --- |
| `VietQREnabled` | Bật phương thức thanh toán |
| `VietQRBankCode` / `VietQRBankAccount` | `TPB` / `10006460824` |
| `VietQRAccountName` | Tên chủ tài khoản (không dấu), hiện trên QR |
| `VietQRVNDRate` | Tỷ giá USD→VND dùng để quy đổi số tiền trên QR |
| `VietQRMinTopUp` | Mức nạp tối thiểu |

Luồng: khách chọn VietQR → backend tạo đơn `pending` + trả ảnh QR (img.vietqr.io)
với số tiền VND và nội dung `DGAI<VQR + 8 ký tự>` → khách quét và chuyển khoản.

### Đối soát tự động

Hai endpoint cho VietQR Callback API:

| Endpoint | Việc |
| --- | --- |
| `POST /vqr/api/token_generate` | Basic auth → bearer HMAC 5 phút |
| `POST /vqr/bank/api/transaction-sync` | Nhận biến động số dư, cộng hạn mức |

Cổng merchant của VietQR ghép base URL với base path, nên khai báo base URL
`https://dgai.io.vn` và base path `vqr`. Hai route tương đương cũng có dưới
`/api/user/vietqr/...` nếu portal của bạn dùng đường dẫn đầy đủ.

`VietQRSyncUsername/Password` là cặp Basic auth **mình tự đặt** rồi gửi cho
VietQR; họ dùng nó gọi `token_generate`. `VietQRSyncSecretKey` là khoá HMAC ký
bearer token (5 phút, chấp nhận cả cửa sổ trước để bù lệch giờ).

QR tạo qua img.vietqr.io nên callback **không có `orderId`** — đối soát dựa vào
nội dung chuyển khoản: bỏ ký tự không phải chữ/số, tìm `DGAI`, lấy đúng
11 ký tự tiếp theo làm `trade_no`. Nhờ vậy ngân hàng thêm khoảng trắng, đổi
hoa/thường hay khách ghi thêm đều khớp.

Nếu chưa có hợp đồng merchant, để trống — quản trị viên xác nhận tay bằng
`POST /api/user/topup/complete` với `trade_no` của đơn.

Đối soát an toàn: replay cùng giao dịch không cộng hai lần; chuyển thiếu tiền bị
từ chối (`AMOUNT_MISMATCH`); giao dịch ghi nợ (D) bị bỏ qua.

### Đối soát qua SePay (khuyến nghị cho TPBank)

VietQR chỉ liên kết được MB Bank và BIDV. Với ngân hàng khác, bật **SePay** —
nó theo dõi thẳng tài khoản nhận tiền và đẩy webhook về mỗi khi có tiền vào.

Khai báo webhook trong SePay:

| Trường | Giá trị |
| --- | --- |
| URL | `https://<domain>/api/sepay/webhook` |
| Xác thực | HMAC-SHA256 |
| Secret Key | cùng giá trị `SePaySecretKey` |

Trong **Cài đặt → Payment Gateway → VietQR**, bật *Enable SePay reconciliation*
và điền `SePayMerchantID` + `SePaySecretKey`. Không cần bật `VietQREnabled`;
bật SePay là đủ để QR xuất hiện ở trang nạp tiền.

`POST /api/sepay/webhook` kiểm tra chữ ký trên raw body với chuỗi
`{timestamp}.{body}`, chấp nhận lệch giờ ±300 giây. Payload khớp đơn qua `code`
(SePay tách theo *Cấu trúc mã thanh toán*) hoặc qua nội dung `DGAI<trade_no>`.
Trả `{"success": true}` cho mọi trường hợp không phải lỗi cộng tiền, để SePay
không retry vô hạn; chỉ trả 500 khi cộng hạn mức thất bại.

Khi SePay bật, nút "Tôi đã thanh toán" trả `reason: "manual"` thay vì hỏi
VietQR, và worker poll `check-order` tự tắt — tránh báo sai "chưa nhận được"
cho khách đã chuyển tiền.

## Đăng nhập Google

Tạo OAuth client trong Google Cloud Console rồi khai báo ở **Cài đặt → Auth →
Custom OAuth**. Chạy wizard để được dẫn từng bước:

```bash
bash scripts/google-oauth-wizard.sh
```

Wizard mở đúng trang Console, nhắc dán redirect URI
`https://<domain>/oauth/google`, rồi ghi provider vào dgai qua API quản trị.

Endpoint dùng:

| Trường | Giá trị |
| --- | --- |
| Authorization | `https://accounts.google.com/o/oauth2/v2/auth` |
| Token | `https://oauth2.googleapis.com/token` |
| UserInfo | `https://openidconnect.googleapis.com/v1/userinfo` |
| Scopes | `openid email profile` |
| User ID | `sub` |
| Username / Email | `email` |
| Display name | `name` |

Consent screen để **Testing** thì chỉ tài khoản trong danh sách Test users đăng
nhập được — đủ cho giai đoạn tạm thời. Muốn mở cho mọi người thì Publish app
(Google sẽ review nếu dùng scope nhạy cảm).

## Kết nối CLI (Claude Code / Codex)

Trong **API Keys**, mở menu của một key → **Connect Claude Code / Codex**.

| Client | Cần chọn | Sinh ra |
| --- | --- | --- |
| Claude Code | model cho Sonnet / Opus / Haiku | bash, PowerShell, `~/.claude/settings.json` |
| Codex | một model GPT | `~/.codex/config.toml`, export `DGAI_API_KEY` |

Claude Code nói Anthropic Messages API → gateway phục vụ tại `POST /v1/messages`.
Codex nói Responses API → `POST /v1/responses` với `wire_api = "responses"`.

Hai biến bắt buộc phía Claude Code:

```bash
export ANTHROPIC_BASE_URL="https://dgai.io.vn"       # origin, không có /v1
export ANTHROPIC_AUTH_TOKEN="sk-..."
```

Phía Codex, key nằm trong biến mà `env_key` trỏ tới:

```toml
model = "gpt-6.1-sol"
model_provider = "dgai"

[model_providers.dgai]
name = "dgai"
base_url = "https://dgai.io.vn/v1"
wire_api = "responses"
env_key = "DGAI_API_KEY"
```

### Giảm ngắt stream khi upstream phản hồi chậm

Production bật heartbeat SSE bằng hai option quản trị:

| Option | Giá trị |
| --- | --- |
| `general_setting.ping_interval_enabled` | `true` |
| `general_setting.ping_interval_seconds` | `10` |

Gateway gửi comment SSE `: PING` trong lúc chờ upstream; client phải bỏ qua
comment này, không coi nó là nội dung model. Không cần restart khi lưu option.
Heartbeat giúp tránh timeout do kết nối im lặng, nhưng không vượt được deadline
tổng hoặc watchdog đòi nội dung thật ở client. Khi heartbeat đã gửi header,
lỗi upstream tiếp theo được trả trong stream; HTTP 200 không chứng minh thành công.

Nếu Hermes vẫn ngắt trong lúc chờ model, kiểm tra phiên bản và các biến sau
trong môi trường chạy Hermes, không phải trong container dgai:

```dotenv
HERMES_STREAM_READ_TIMEOUT=300
HERMES_STREAM_STALE_TIMEOUT=300
```

Khởi động lại tiến trình Hermes sau khi thay đổi. Watchdog stale có thể bỏ qua
comment SSE và chỉ tính nội dung model, nên vẫn cần thời gian chờ riêng.
Xem [tài liệu Hermes](https://hermes-agent.nousresearch.com/docs/reference/environment-variables/).
Không tự giảm reasoning hoặc cắt context của khách tại gateway; người dùng có
thể chủ động compact hội thoại và giảm reasoning để rút ngắn thời gian chờ.

`client_gone` chỉ cho biết phía gọi đã ngắt, không tự chứng minh nguyên nhân
hoặc miễn phí. Khi đối soát phải xem cả `request_id`, trạng thái kết thúc stream,
usage upstream hay ước lượng local, và quota ghi nhận.

## Tài liệu trong ứng dụng

Trang `/docs` phục vụ tài liệu riêng của dgai (nội dung ở
`web/src/features/docs/content.ts`): bắt đầu nhanh, tham chiếu API, model và
giá, ví và nạp tiền. Trang không liên kết ra tài liệu bên ngoài.

## Phát triển

```bash
# Backend + PostgreSQL + Redis
docker compose -f docker-compose.dev.yml up -d --build

# Frontend (proxy /api và /v1 về :3000)
cd web && bun run dev

# Kiểm thử
make test
```

## Giấy phép

AGPL-3.0. Xem `LICENSE` và `NOTICE`. Bản quyền gốc và yêu cầu ghi công thuộc về
những người đóng góp new-api; các thay đổi của dgai được ghi nhận trong lịch sử
commit.
