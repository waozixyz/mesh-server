package server

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"mesh/internal/authn"
	"mesh/internal/netutil"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type LinkInput struct {
	ID   string `json:"id"`
	Slot string `json:"slot,omitempty"`
	Data string `json:"data,omitempty"`
}

type LinkMessage struct {
	Data string `json:"data"`
}

type LinkStatus struct {
	Ok bool `json:"ok"`
}

type LinkEntry struct {
	Request   string
	Response  string
	ExpiresAt time.Time
	Closed    bool
}

type Links struct {
	Mu      sync.Mutex
	Entries map[string]LinkEntry
	Limiter *transport.RateLimiter
}

var deviceLinks Links

func deviceLinkLifetime() time.Duration {
	return 10 * time.Minute
}

func deviceLinkGuard(writer http.ResponseWriter, request *http.Request) bool {
	deviceLinks.Mu.Lock()
	if deviceLinks.Limiter == nil {
		deviceLinks.Limiter = transport.NewRateLimiter()
	}
	limiter := deviceLinks.Limiter
	deviceLinks.Mu.Unlock()
	fields := []string{"device-link:", netutil.ClientAddressFromRequest(request)}
	if !transport.RateLimitAllow(limiter, strings.Join(fields, ""), 300, time.Minute) {
		transport.WriteError(writer, 429, "device link rate limit exceeded")
		return false
	}
	return true
}

func deviceLinkReadInput(writer http.ResponseWriter, request *http.Request, input *LinkInput) bool {
	raw := transport.ReadJSON(writer, request, 17408)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, input) != nil) || !authn.DeviceLinkRulesIDValid(input.ID) {
		transport.WriteError(writer, 400, "invalid device link")
		return false
	}
	return true
}

func deviceLinkPrune(now time.Time) {
	keys := make([]string, 0, len(deviceLinks.Entries))
	for key := range deviceLinks.Entries {
		keys = append(keys, key)
	}
	for _, key := range keys {
		entry := deviceLinks.Entries[key]
		if now.After(entry.ExpiresAt) {
			delete(deviceLinks.Entries,
				key,
			)
		}
	}
}

func deviceLinkPut(writer http.ResponseWriter, request *http.Request) {
	if !deviceLinkGuard(writer, request) {
		return
	}
	var input LinkInput
	if !deviceLinkReadInput(writer, request, &input) {
		return
	}
	if !authn.DeviceLinkRulesSlotValid(input.Slot) || len(input.Data) == 0 || len(input.Data) > 16384 {
		transport.WriteError(writer, 400, "invalid device link message")
		return
	}
	now := time.Now()
	deviceLinks.Mu.Lock()
	if int64(len(deviceLinks.Entries)) >=
		4096 {
		deviceLinkPrune(now)
	}
	entry := deviceLinks.Entries[input.ID]
	if now.After(entry.ExpiresAt) {
		if int64(len(deviceLinks.Entries)) >=
			4096 {
			transport.WriteError(writer, 503, "device links are busy")
			deviceLinks.Mu.Unlock()
			return
		}
		entry = LinkEntry{ExpiresAt: now.Add(deviceLinkLifetime())}
	}
	if entry.Closed {
		transport.WriteError(writer, 409, "device link closed")
		deviceLinks.Mu.Unlock()
		return
	}
	if input.Slot == "request" {
		if entry.Request != "" {
			transport.WriteError(writer, 409, "device link request already sent")
			deviceLinks.Mu.Unlock()
			return
		}
		entry.Request = input.Data
	} else {
		if entry.Response != "" {
			transport.WriteError(writer, 409, "device link response already sent")
			deviceLinks.Mu.Unlock()
			return
		}
		entry.Response = input.Data
	}
	if deviceLinks.Entries == nil {
		deviceLinks.Entries = make(map[string]LinkEntry)
	}
	deviceLinks.Entries[input.ID] = entry
	transport.WriteJSON(writer, 200, LinkStatus{Ok: true})
	deviceLinks.Mu.Unlock()
}

func deviceLinkGet(writer http.ResponseWriter, request *http.Request) {
	if !deviceLinkGuard(writer, request) {
		return
	}
	var input LinkInput
	if !deviceLinkReadInput(writer, request, &input) {
		return
	}
	if !authn.DeviceLinkRulesSlotValid(input.Slot) {
		transport.WriteError(writer, 400, "invalid device link slot")
		return
	}
	now := time.Now()
	deviceLinks.Mu.Lock()
	entry := deviceLinks.Entries[input.ID]
	if now.After(entry.ExpiresAt) {
		transport.WriteError(writer, 404, "device link waiting")
		deviceLinks.Mu.Unlock()
		return
	}
	data := ""
	if input.Slot == "request" {
		data = entry.Request
	} else {
		data = entry.Response
	}
	if data == "" {
		transport.WriteError(writer, 404, "device link waiting")
		deviceLinks.Mu.Unlock()
		return
	}
	transport.WriteJSON(writer, 200, LinkMessage{Data: data})
	deviceLinks.Mu.Unlock()
}

func deviceLinkClose(writer http.ResponseWriter, request *http.Request) {
	if !deviceLinkGuard(writer, request) {
		return
	}
	var input LinkInput
	if !deviceLinkReadInput(writer, request, &input) {
		return
	}
	now := time.Now()
	deviceLinks.Mu.Lock()
	entry := deviceLinks.Entries[input.ID]
	if now.After(entry.ExpiresAt) {
		delete(deviceLinks.Entries,
			input.ID,
		)
	} else {
		if deviceLinks.Entries == nil {
			deviceLinks.Entries = make(map[string]LinkEntry)
		}
		deviceLinks.Entries[input.ID] = LinkEntry{ExpiresAt: entry.ExpiresAt, Closed: true}
	}
	transport.WriteJSON(writer, 200, LinkStatus{Ok: true})
	deviceLinks.Mu.Unlock()
}
