package server

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestLumiVoiceTranscription(t *testing.T) {
	const route = "/api/v1/lumi/transcribe"
	server, _, _ := testServer(t)
	handler := server.Routes()
	identity := newTestIdentity(t, handler, 0x57)
	if reply := chatRequest(handler, testIdentity{}, route, "{}"); reply.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth: %d", reply.Code)
	}
	server.Cfg.WhisperModel = "disabled-in-test"
	if reply := chatRequest(handler, identity, route, `{"audio":"AAAA"}`); reply.Code != http.StatusBadRequest {
		t.Fatalf("invalid audio: %d", reply.Code)
	}
	if os.Getenv("LUMI_VOICE_TEST_WAV") == "" {
		return
	}
	clip, err := os.ReadFile(os.Getenv("LUMI_VOICE_TEST_WAV"))
	if err != nil {
		t.Fatal(err)
	}
	server.Cfg.WhisperModel = os.Getenv("MESH_WHISPER_MODEL")
	server.Cfg.WhisperCLI = os.Getenv("MESH_WHISPER_CLI")
	send := func(clip []byte, status int) string {
		input, err := json.Marshal(map[string][]byte{"audio": clip})
		if err != nil {
			t.Fatal(err)
		}
		reply := chatRequest(handler, identity, route, string(input))
		if reply.Code != status {
			t.Fatalf("expected %d, got %d: %s", status, reply.Code, reply.Body.String())
		}
		return reply.Body.String()
	}
	server.voiceWorker.Lock()
	send(clip, 429)
	server.voiceWorker.Unlock()
	result := send(clip, 200)
	if !strings.Contains(strings.ToLower(result), "country") {
		t.Fatal(result)
	}
	t.Log(result)
	binary.LittleEndian.PutUint32(clip[24:], 48000)
	send(clip, 400)
}
