package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/transport"
)

const voiceTimeout = 60 * time.Second

// Lumi records a canonical PCM header. Check the actual frame count before
// giving a clip to the decoder so duration and memory use stay bounded.
func validVoiceClip(audio []byte) bool {
	if len(audio) <= 44 || len(audio) > 44+60*32000 || len(audio)%2 != 0 {
		return false
	}
	le := binary.LittleEndian
	return string(audio[:4]) == "RIFF" && le.Uint32(audio[4:]) == uint32(len(audio)-8) &&
		string(audio[8:16]) == "WAVEfmt " && le.Uint32(audio[16:]) == 16 &&
		le.Uint16(audio[20:]) == 1 && le.Uint16(audio[22:]) == 1 &&
		le.Uint32(audio[24:]) == 16000 && le.Uint32(audio[28:]) == 32000 &&
		le.Uint16(audio[32:]) == 2 && le.Uint16(audio[34:]) == 16 &&
		string(audio[36:40]) == "data" && le.Uint32(audio[40:]) == uint32(len(audio)-44)
}

func (server *Server) handleVoiceTranscription(writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(server.Store.Database, request, server.Cfg.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, server.Metrics, user.Authentication)
		return
	}
	if server.Cfg.WhisperModel == "" {
		transport.WriteError(writer, http.StatusServiceUnavailable, "voice transcription unavailable")
		return
	}
	var input struct {
		Audio []byte `json:"audio"`
	}
	body := transport.ReadJSON(writer, request, 2561024)
	if body.Error != nil || json.Unmarshal(body.Value, &input) != nil || !validVoiceClip(input.Audio) {
		transport.WriteError(writer, http.StatusBadRequest, "expected a mono 16 kHz PCM WAV of up to 60 seconds")
		return
	}
	if !server.voiceWorker.TryLock() {
		transport.WriteError(writer, http.StatusTooManyRequests, "voice transcription busy")
		return
	}
	defer server.voiceWorker.Unlock()
	chatAllowSlowAnswer(writer, int64(voiceTimeout))
	ctx, cancel := context.WithTimeout(request.Context(), voiceTimeout)
	defer cancel()
	// The local model reads the WAV from stdin. No recording is written to the
	// account store or a temporary file, and no provider receives it.
	command := exec.CommandContext(ctx, server.Cfg.WhisperCLI, "-m", server.Cfg.WhisperModel, "-l", "auto", "-t", "2", "-np", "-nt", "-otxt", "-of", "-", "-f", "-")
	command.Stdin = bytes.NewReader(input.Audio)
	output, err := command.Output()
	if err != nil {
		transport.WriteError(writer, http.StatusServiceUnavailable, "voice transcription failed")
		return
	}
	text := strings.TrimSpace(string(output))
	if len(text) == 0 || len(text) > 16384 {
		transport.WriteError(writer, http.StatusUnprocessableEntity, "no usable transcript")
		return
	}
	writer.Header().Set("Cache-Control", "no-store")
	transport.WriteJSON(writer, http.StatusOK, map[string]string{"text": text})
}
