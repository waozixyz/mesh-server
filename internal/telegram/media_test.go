package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDownloadPhotoBoundsPathsAndRedirects(t *testing.T) {
	for _, test := range []struct {
		name     string
		path     string
		size     int64
		body     string
		redirect bool
		want     bool
	}{
		{name: "bounded image", path: "photos/file.png", size: 4, body: "data", want: true},
		{name: "absolute path", path: "/photos/file.png"},
		{name: "parent path", path: "../other"},
		{name: "parent alone", path: ".."},
		{name: "encoded traversal", path: "%2e%2e/other"},
		{name: "query", path: "photos/file?token=secret"},
		{name: "oversize metadata", path: "photos/file.png", size: 9},
		{name: "oversize stream", path: "photos/file.png", size: 0, body: "123456789"},
		{name: "redirect", path: "photos/file.png", size: 4, redirect: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			escaped := false
			destination := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				escaped = true
			}))
			defer destination.Close()
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path == "/botfixture-token/getFile" {
					if err := json.NewEncoder(writer).Encode(map[string]any{"ok": true, "result": map[string]any{"file_path": test.path, "file_size": test.size}}); err != nil {
						t.Error(err)
					}
					return
				}
				if test.redirect {
					http.Redirect(writer, request, destination.URL, http.StatusFound)
					return
				}
				if _, err := writer.Write([]byte(test.body)); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			oldBase, oldClient := TelegramAPIBase, TelegramHTTPClient
			TelegramAPIBase, TelegramHTTPClient = server.URL, server.Client()
			defer func() { TelegramAPIBase, TelegramHTTPClient = oldBase, oldClient }()
			data, err := DownloadPhoto(context.Background(), "fixture-token", "synthetic-id", 8)
			if (err == nil) != test.want || escaped {
				t.Fatalf("download result: success=%v redirected=%v", err == nil, escaped)
			}
			if test.want && string(data) != test.body {
				t.Fatal("download changed binary content")
			}
			if err != nil && (strings.Contains(err.Error(), "fixture-token") || strings.Contains(err.Error(), server.URL)) {
				t.Fatal("credential-bearing URL exposed in error")
			}
		})
	}
}
