package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// DownloadPhoto never exposes a credential-bearing Telegram URL to callers.
func DownloadPhoto(ctx context.Context, token, fileID string, limit int64) ([]byte, error) {
	failed := errors.New("telegram image unavailable")
	if token == "" || fileID == "" || len(fileID) > 1024 || limit <= 0 {
		return nil, failed
	}
	metadata := CallJSON(ctx, token, "getFile", map[string]string{"file_id": fileID})
	var answer struct {
		OK     bool `json:"ok"`
		Result struct {
			Path string `json:"file_path"`
			Size int64  `json:"file_size"`
		} `json:"result"`
	}
	if !metadata.Ok || json.Unmarshal(metadata.Bytes, &answer) != nil || !answer.OK {
		return nil, failed
	}
	filePath := answer.Result.Path
	if filePath == "" || filePath == ".." || strings.HasPrefix(filePath, "../") || strings.HasPrefix(filePath, "/") || path.Clean(filePath) != filePath || strings.ContainsAny(filePath, "\\?#%") || answer.Result.Size > limit {
		return nil, failed
	}
	endpoint := TelegramAPIBase + "/file/bot" + token + "/" + filePath
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return nil, failed
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, failed
	}
	client := http.Client{Timeout: 20 * time.Second}
	if TelegramHTTPClient != nil {
		client = *TelegramHTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return nil, failed
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK || response.ContentLength > limit {
		return nil, failed
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, failed
	}
	return data, nil
}
