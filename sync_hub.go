package main

import "sync"

type SyncEvent struct {
	Type          string `json:"type"`
	UserIDHash    string `json:"user_id_hash"`
	ServerVersion int64  `json:"server_version"`
}

type SyncHub struct {
	Mutex         sync.Mutex
	Subscriptions map[string]map[*Subscription]bool
}

type Subscription struct {
	Channel chan SyncEvent
}

type SyncHubStats struct {
	Connections int
	Users       int
}

func syncHubNew() *SyncHub {
	return &SyncHub{Subscriptions: make(map[string]map[*Subscription]bool)}
}

func syncHubSubscribe(hub *SyncHub, userID string) *Subscription {
	sub := &Subscription{Channel: make(chan SyncEvent, 8)}
	hub.Mutex.Lock()
	defer hub.Mutex.Unlock()
	if hub.Subscriptions[userID] == nil {
		hub.Subscriptions[userID] = make(map[*Subscription]bool)
	}
	hub.Subscriptions[userID][sub] = true
	return sub
}

func syncHubUnsubscribe(hub *SyncHub, userID string, sub *Subscription) {
	hub.Mutex.Lock()
	defer hub.Mutex.Unlock()
	delete(hub.Subscriptions[userID], sub)
	if len(hub.Subscriptions[userID]) == 0 {
		delete(hub.Subscriptions, userID)
	}
	close(sub.Channel)
}

func syncHubPublish(hub *SyncHub, userID string, version int64) {
	event := SyncEvent{Type: "sync_changed", UserIDHash: userID, ServerVersion: version}
	hub.Mutex.Lock()
	defer hub.Mutex.Unlock()
	for sub := range hub.Subscriptions[userID] {
		// Slow sockets already have a notification pending. Never block a sync write.
		select {
		case sub.Channel <- event:
		default:
		}
	}
}

func syncHubCount(hub *SyncHub, userID string) int {
	hub.Mutex.Lock()
	defer hub.Mutex.Unlock()
	return len(hub.Subscriptions[userID])
}

func syncHubTotal(hub *SyncHub) int {
	return syncHubStats(hub).Connections
}

func syncHubStats(hub *SyncHub) SyncHubStats {
	hub.Mutex.Lock()
	defer hub.Mutex.Unlock()
	var result SyncHubStats
	for _, subs := range hub.Subscriptions {
		if len(subs) > 0 {
			result.Users++
			result.Connections += len(subs)
		}
	}
	return result
}
