package config

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// DecodeQRImage reads the text stored in a QR image.
// Camera capture is intentionally out of scope for the desktop client; import a
// screenshot or an exported QR PNG/JPEG instead. Android scans with the camera.
func DecodeQRImage(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("打开二维码图片失败: %w", err)
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("无法解码图片（支持 PNG/JPEG/GIF）: %w", err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("二维码预处理失败: %w", err)
	}
	result, err := qrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		return "", fmt.Errorf("未识别到二维码，请使用清晰的 WireGuard 配置二维码截图: %w", err)
	}
	text := strings.TrimSpace(result.GetText())
	if text == "" {
		return "", fmt.Errorf("二维码内容为空")
	}
	return text, nil
}

// LoadQRImage decodes a single WireGuard config from a QR image.
func LoadQRImage(path string) (*Config, error) {
	text, err := DecodeQRImage(path)
	if err != nil {
		return nil, err
	}
	parsed, err := ParseSubscription(text)
	if err != nil {
		return nil, fmt.Errorf("二维码内容不是有效 WireGuard 配置: %w", err)
	}
	if len(parsed.Nodes) == 0 || parsed.Nodes[0].Config == nil {
		return nil, fmt.Errorf("二维码内容不是有效 WireGuard 配置")
	}
	return parsed.Nodes[0].Config, nil
}
