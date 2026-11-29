package service

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

const (
	telegramAvatarPathEnv  = "DGAI_TELEGRAM_AVATAR_PATH"
	telegramAvatarSitePath = "/logo.png"
	telegramAvatarMaxBytes = 8 << 20
)

// setTelegramAvatar uploads the bot profile photo once per process start.
// Telegram only accepts a static JPEG, so a PNG logo is re-encoded first.
func (bot *telegramBot) setTelegramAvatar() {
	raw, source, err := readAvatarSource()
	if err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	photo, err := encodeAvatarJPEG(raw)
	if err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	// setMyProfilePhoto takes the photo description as JSON-RPC style parts, not
	// a plain file field: "photo" must point at the multipart attachment name.
	if err := writer.WriteField("photo", `{"type":"static","photo":"attach://avatar.jpg"}`); err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	part, err := writer.CreateFormFile("avatar.jpg", "avatar.jpg")
	if err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	if _, err := part.Write(photo); err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	if err := writer.Close(); err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	request, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/bot%s/setMyProfilePhoto", bot.apiBaseURL, bot.token), &body)
	if err != nil {
		common.SysLog(common.LogText("Telegram avatar skipped: %s", err.Error()))
		return
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := bot.doRequest("setMyProfilePhoto", request, nil); err != nil {
		common.SysLog(common.LogText("Telegram avatar upload failed: %s", err.Error()))
		return
	}
	common.SysLog(common.LogText("Telegram avatar updated from %s", source))
}

// readAvatarSource prefers an explicit file path, then the site logo. The
// container ships no static files, so the deployed site is the reliable source.
func readAvatarSource() ([]byte, string, error) {
	if path := strings.TrimSpace(os.Getenv(telegramAvatarPathEnv)); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, path, err
		}
		return raw, path, nil
	}
	base := strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
	if base == "" {
		return nil, "", fmt.Errorf("%s is not set and the server address is empty", telegramAvatarPathEnv)
	}
	target := base + telegramAvatarSitePath
	// The logo is our own address, so it is fetched directly: an ambient proxy
	// (system registry on Windows, $HTTP_PROXY elsewhere) must not intercept it.
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{}}
	response, err := client.Get(target)
	if err != nil {
		return nil, target, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, target, fmt.Errorf("avatar returned HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, telegramAvatarMaxBytes))
	if err != nil {
		return nil, target, err
	}
	if len(raw) == 0 {
		return nil, target, fmt.Errorf("avatar response was empty")
	}
	return raw, target, nil
}

// encodeAvatarJPEG decodes any image Go understands into a JPEG the Bot API
// accepts for InputProfilePhotoStatic.
func encodeAvatarJPEG(raw []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
