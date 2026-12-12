package main

import "strings"

type Challenge struct {
	User      string
	Nonce     []byte
	ExpiresAt Time
}

type ChallengeStore struct {
	Mu     Mutex
	Ttl    Duration
	ByUser map[string]Challenge
}

type IssuedChallenge struct {
	Nonce []byte
	Error Error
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

var ErrChallengesBusy Error

func challengePrune(store *ChallengeStore, now Time) {
	value_0 := store.ByUser
	value_1 := make([]string, 0, len(value_0))
	for value_2 := range value_0 {
		value_1 = append(value_1, value_2)
	}
	keys := value_1
	for _, key := range keys {
		item := store.ByUser[key]
		if timeAfter(now, item.ExpiresAt) {
			delete(store.ByUser,
				key,
			)
		}
	}
}

func challengeBound(store *ChallengeStore, userID string) {
	for {
		value_0 := store.ByUser
		value_1 := make([]string, 0, len(value_0))
		for value_2 := range value_0 {
			value_1 = append(value_1, value_2)
		}
		keys := value_1
		count := 0
		oldest := ""
		var oldestExpiry Time
		for _, key := range keys {
			item := store.ByUser[key]
			if item.User != userID {
				continue
			}
			count += 1
			if oldest == "" || timeAfter(oldestExpiry, item.ExpiresAt) {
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

func challengeKey(userID string, nonce []byte) string {
	encoded := codecEncodeBase64(string(nonce), false, true)
	parts := []string{userID, "\n", encoded.Value}
	return strings.Join(parts, "")
}

func challengeNew(ttl Duration) *ChallengeStore {
	store := new(ChallengeStore)
	store.Ttl = ttl
	value_1 := &store.ByUser
	if (*value_1) == nil {
		(*value_1) = make(map[string]Challenge)
	}
	return store
}

func challengeIssue(store *ChallengeStore, userID string) IssuedChallenge {
	var result IssuedChallenge
	nonce := make([]byte, 32)
	random := randomFill(nonce)
	if random.Error != nil {
		result.Error = random.Error
		return result
	}
	syncLock(&store.Mu)
	challengePrune(store,
		timeNow())
	if int64(len(store.ByUser)) >=
		65536 {
		result.Error = ErrChallengesBusy
		cleanup_return_0 := result
		syncUnlock(&store.Mu)
		return cleanup_return_0
	}
	challengeBound(store, userID)
	var item Challenge
	item.User = userID
	item.Nonce = nonce
	item.ExpiresAt = timeAdd(timeNow(),
		store.Ttl)
	value_10 := &store.ByUser
	value_11 := challengeKey(userID, nonce)
	value_13 := item
	if (*value_10) == nil {
		(*value_10) = make(map[string]Challenge)
	}
	(*value_10)[value_11] = value_13
	result.Nonce = nonce
	cleanup_return_1 := result
	syncUnlock(&store.Mu)
	return cleanup_return_1
}

func challengeOutstanding(store *ChallengeStore, userID string) []Pending {
	syncLock(&store.Mu)
	challengePrune(store,
		timeNow())
	var result []Pending
	value_1 := store.ByUser
	value_2 := make([]string, 0, len(value_1))
	for value_3 := range value_1 {
		value_2 = append(value_2, value_3)
	}
	keys := value_2
	for it_index := int64(0); it_index < int64(len(keys)); it_index++ {
		key := keys[it_index]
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
	cleanup_return_0 := result
	syncUnlock(&store.Mu)
	return cleanup_return_0
}

func challengeTake(store *ChallengeStore, key string) bool {
	syncLock(&store.Mu)
	value_0 := store.ByUser
	value_1 := key
	var value_2 optionalChallenge
	value_2.Value, value_2.HasValue = value_0[value_1]
	item := value_2
	if !item.HasValue {
		cleanup_return_0 := false
		syncUnlock(&store.Mu)
		return cleanup_return_0
	}
	delete(store.ByUser,
		key,
	)
	cleanup_return_1 := !timeAfter(timeNow(),
		item.Value.ExpiresAt)
	syncUnlock(&store.Mu)
	return cleanup_return_1
}

func challengePeekBase64(store *ChallengeStore, userID string) ChallengePreview {
	var result ChallengePreview
	pending := challengeOutstanding(store, userID)
	if len(pending) == 0 {
		return result
	}
	encoded := codecEncodeBase64(string((pending[0]).Nonce), false, true)
	result.Nonce = encoded.Value
	result.Found = true
	return result
}

func init() {
	ErrChallengesBusy = errorsNew("too many outstanding challenges")
}
