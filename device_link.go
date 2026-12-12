package main

import "strings"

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
	ExpiresAt Time
	Closed    bool
}

type Links struct {
	Mu      Mutex
	Entries map[string]LinkEntry
	Limiter *RateLimiter
}

var device_links Links

func deviceLinkLifetime() Duration {
	return Duration(600000000000)
}

func deviceLinkGuard(writer ResponseWriter, request *Request) bool {
	syncLock(&device_links.Mu)
	if device_links.Limiter == nil {
		device_links.Limiter = rateLimitNew()
	}
	limiter := device_links.Limiter
	syncUnlock(&device_links.Mu)
	fields := []string{"device-link:", clientAddressFromRequest(request)}
	if !rateLimitAllow(limiter, strings.Join(fields, ""), 300, Duration(60000000000)) {
		responseError(writer, 429, "device link rate limit exceeded")
		return false
	}
	return true
}

func deviceLinkReadInput(writer ResponseWriter, request *Request, input *LinkInput) bool {
	raw := httpBodyReadJSON(writer, request, 17408)
	if raw.Error != nil || (strictJsonDecode(raw.Value, input) !=
		nil) || !deviceLinkRulesIDValid(input.ID) {
		responseError(writer, 400, "invalid device link")
		return false
	}
	return true
}

func deviceLinkPrune(now Time) {
	var value_0 = device_links.Entries
	var value_1 = make([]string, 0, len(value_0))
	for value_2 := range value_0 {
		value_1 = append(value_1, value_2)
	}
	keys := value_1
	for _, key := range keys {
		entry := device_links.Entries[key]
		if timeAfter(now, entry.ExpiresAt) {
			delete(device_links.Entries,
				key,
			)
		}
	}
}

func deviceLinkPut(writer ResponseWriter, request *Request) {
	if !deviceLinkGuard(writer, request) {
		return
	}
	var input LinkInput
	if !deviceLinkReadInput(writer, request, &input) {
		return
	}
	if !deviceLinkRulesSlotValid(input.Slot) || len(input.Data) == 0 || len(input.Data) > 16384 {
		responseError(writer, 400, "invalid device link message")
		return
	}
	now := timeNow()
	syncLock(&device_links.Mu)
	if int64(len(device_links.Entries)) >=
		4096 {
		deviceLinkPrune(now)
	}
	entry := device_links.Entries[input.ID]
	if timeAfter(now, entry.ExpiresAt) {
		if int64(len(device_links.Entries)) >=
			4096 {
			responseError(writer, 503, "device links are busy")
			syncUnlock(&device_links.Mu)
			return
		}
		var value_10 LinkEntry
		value_10.ExpiresAt = timeAdd(now, deviceLinkLifetime())
		entry = value_10
	}
	if entry.Closed {
		responseError(writer, 409, "device link closed")
		syncUnlock(&device_links.Mu)
		return
	}
	if input.Slot == "request" {
		if entry.Request != "" {
			responseError(writer, 409, "device link request already sent")
			syncUnlock(&device_links.Mu)
			return
		}
		entry.Request = input.Data
	} else {
		if entry.Response != "" {
			responseError(writer, 409, "device link response already sent")
			syncUnlock(&device_links.Mu)
			return
		}
		entry.Response = input.Data
	}
	var value_14 = &device_links.Entries
	value_15 := input.ID
	var value_16 = entry
	if (*value_14) == nil {
		(*value_14) = make(map[string]LinkEntry)
	}
	(*value_14)[value_15] = value_16
	responseJSON(writer, 200, LinkStatus{Ok: true})
	syncUnlock(&device_links.Mu)
}

func deviceLinkGet(writer ResponseWriter, request *Request) {
	if !deviceLinkGuard(writer, request) {
		return
	}
	var input LinkInput
	if !deviceLinkReadInput(writer, request, &input) {
		return
	}
	if !deviceLinkRulesSlotValid(input.Slot) {
		responseError(writer, 400, "invalid device link slot")
		return
	}
	now := timeNow()
	syncLock(&device_links.Mu)
	entry := device_links.Entries[input.ID]
	if timeAfter(now, entry.ExpiresAt) {
		responseError(writer, 404, "device link waiting")
		syncUnlock(&device_links.Mu)
		return
	}
	value_6 := ""
	if input.Slot == "request" {
		value_6 = entry.Request
	} else {
		value_6 = entry.Response
	}
	data := value_6
	if data == "" {
		responseError(writer, 404, "device link waiting")
		syncUnlock(&device_links.Mu)
		return
	}
	responseJSON(writer, 200, LinkMessage{Data: data})
	syncUnlock(&device_links.Mu)
}

func deviceLinkClose(writer ResponseWriter, request *Request) {
	if !deviceLinkGuard(writer, request) {
		return
	}
	var input LinkInput
	if !deviceLinkReadInput(writer, request, &input) {
		return
	}
	now := timeNow()
	syncLock(&device_links.Mu)
	entry := device_links.Entries[input.ID]
	if timeAfter(now, entry.ExpiresAt) {
		delete(device_links.Entries,
			input.ID,
		)
	} else {
		var value_7 = &device_links.Entries
		value_8 := input.ID
		value_9 := LinkEntry{ExpiresAt: entry.ExpiresAt, Closed: true}
		if (*value_7) == nil {
			(*value_7) = make(map[string]LinkEntry)
		}
		(*value_7)[value_8] = value_9
	}
	responseJSON(writer, 200, LinkStatus{Ok: true})
	syncUnlock(&device_links.Mu)
}
