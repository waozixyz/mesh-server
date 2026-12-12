package authn

import (
	"errors"
	"strings"
	"sync"
	"time"

	"mesh/internal/signing"
	"mesh/internal/wire"
)

type Challenge struct {
	User      string
	Nonce     []byte
	ExpiresAt time.Time
}

type ChallengeStore struct {
	Mu     sync.Mutex
	Ttl    time.Duration
	ByUser map[string]Challenge
}

type IssuedChallenge struct {
	Nonce []byte
	Error error
}

type Pending struct {
	Key   string
	Nonce []byte
}

type ChallengePreview struct {
	Nonce string
	Found bool
}

type optionalChallenge struct {
	HasValue bool
	Value    Challenge
}

var ErrChallengesBusy error

func challengePrune(store *ChallengeStore, now time.Time) {
	keys := make([]string, 0, len(store.ByUser))
	for userKey := range store.ByUser {
		keys = append(keys, userKey)
	}
	for _, key := range keys {
		item := store.ByUser[key]
		if now.After(item.ExpiresAt) {
			delete(store.ByUser,
				key,
			)
		}
	}
}

func challengeBound(store *ChallengeStore, userID string) {
	for {
		keys := make([]string, 0, len(store.ByUser))
		for userKey := range store.ByUser {
			keys = append(keys, userKey)
		}
		count := 0
		oldest := ""
		var oldestExpiry time.Time
		for _, key := range keys {
			item := store.ByUser[key]
			if item.User != userID {
				continue
			}
			count += 1
			if oldest == "" || oldestExpiry.After(item.ExpiresAt) {
				oldest = key
				oldestExpiry = item.ExpiresAt
			}
		}
		if count < 8 {
			return
		}
		delete(store.ByUser,
			oldest,
		)
	}
}

func ChallengeKey(userID string, nonce []byte) string {
	encoded := wire.EncodeBase64(string(nonce), false, true)
	parts := []string{userID, "\n", encoded.Value}
	return strings.Join(parts, "")
}

func NewChallengeStore(ttl time.Duration) *ChallengeStore {
	store := new(ChallengeStore)
	store.Ttl = ttl
	if store.ByUser == nil {
		store.ByUser = make(map[string]Challenge)
	}
	return store
}

func ChallengeIssue(store *ChallengeStore, userID string) IssuedChallenge {
	var result IssuedChallenge
	nonce := make([]byte, 32)
	random := signing.RandomFill(nonce)
	if random.Error != nil {
		result.Error = random.Error
		return result
	}
	store.Mu.Lock()
	defer store.Mu.Unlock()
	challengePrune(store,
		time.Now())
	if int64(len(store.ByUser)) >=
		65536 {
		result.Error = ErrChallengesBusy
		return result
	}
	challengeBound(store, userID)
	var item Challenge
	item.User = userID
	item.Nonce = nonce
	item.ExpiresAt = time.Now().Add(store.Ttl)
	if store.ByUser == nil {
		store.ByUser = make(map[string]Challenge)
	}
	store.ByUser[ChallengeKey(userID, nonce)] = item
	result.Nonce = nonce
	return result
}

func ChallengeOutstanding(store *ChallengeStore, userID string) []Pending {
	store.Mu.Lock()
	defer store.Mu.Unlock()
	challengePrune(store,
		time.Now())
	var result []Pending
	keys := make([]string, 0, len(store.ByUser))
	for userKey := range store.ByUser {
		keys = append(keys, userKey)
	}
	for index := int64(0); index < int64(len(keys)); index++ {
		key := keys[index]
		item := store.ByUser[key]
		if item.User != userID {
			continue
		}
		var pending Pending
		pending.Key = key
		pending.Nonce = item.Nonce
		result = append(result, pending)
	}
	for i := int64(1); i < int64(len(result)); i++ {
		j := i
		for j > 0 && store.ByUser[result[j].Key].ExpiresAt.After(store.ByUser[result[j-1].Key].ExpiresAt) {
			swap := result[j]
			result[j] = result[(j - 1)]
			result[(j - 1)] = swap
			j--
		}
	}
	return result
}

func ChallengeTake(store *ChallengeStore, key string) bool {
	store.Mu.Lock()
	defer store.Mu.Unlock()
	var item optionalChallenge
	item.Value, item.HasValue = store.ByUser[key]
	if !item.HasValue {
		return false
	}
	delete(store.ByUser,
		key,
	)
	return !time.Now().After(item.Value.ExpiresAt)
}

func challengePeekBase64(store *ChallengeStore, userID string) ChallengePreview {
	var result ChallengePreview
	pending := ChallengeOutstanding(store, userID)
	if len(pending) == 0 {
		return result
	}
	encoded := wire.EncodeBase64(string((pending[0]).Nonce), false, true)
	result.Nonce = encoded.Value
	result.Found = true
	return result
}

func init() {
	ErrChallengesBusy = errors.New("too many outstanding challenges")
}
