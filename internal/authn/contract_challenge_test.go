package authn

import (
	"bytes"
	"encoding/base64"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestContractChallengeOverlappingIssuesStayUsable(t *testing.T) {
	store := NewChallengeStore(time.Minute)
	first := ChallengeIssue(store, "alice")
	if first.Error != nil || len(first.Nonce) != 32 {
		t.Fatalf("issue failed: %#v", first)
	}
	second := ChallengeIssue(store, "alice")
	if second.Error != nil || len(second.Nonce) != 32 {
		t.Fatalf("second issue failed: %#v", second)
	}
	pending := ChallengeOutstanding(store, "alice")
	if len(pending) != 2 || !bytes.Equal(pending[0].Nonce, second.Nonce) || !bytes.Equal(pending[1].Nonce, first.Nonce) {
		t.Fatalf("both challenges must stay outstanding, newest first: %#v", pending)
	}
	preview := challengePeekBase64(store, "alice")
	if !preview.Found || preview.Nonce != base64.StdEncoding.EncodeToString(second.Nonce) {
		t.Fatalf("preview changed nonce or encoding: %#v", preview)
	}
	if !ChallengeTake(store, ChallengeKey("alice", first.Nonce)) {
		t.Fatal("the older challenge was replaced")
	}
	if ChallengeTake(store, ChallengeKey("alice", first.Nonce)) {
		t.Fatal("a used challenge was reusable")
	}
	pending = ChallengeOutstanding(store, "alice")
	if len(pending) != 1 || !bytes.Equal(pending[0].Nonce, second.Nonce) {
		t.Fatalf("taking one challenge removed another: %#v", pending)
	}
	if len(ChallengeOutstanding(store, "bob")) != 0 || ChallengeTake(store, ChallengeKey("bob", second.Nonce)) {
		t.Fatal("another account reached alice's challenge")
	}
	if missing := challengePeekBase64(store, "unknown"); missing.Found || missing.Nonce != "" {
		t.Fatalf("missing challenge was exposed: %#v", missing)
	}
}

func TestContractChallengeBoundsEachAccount(t *testing.T) {
	store := NewChallengeStore(time.Minute)
	var issued [][]byte
	for i := 0; i < MaxOutstanding+2; i++ {
		result := ChallengeIssue(store, "alice")
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		issued = append(issued, result.Nonce)
		time.Sleep(time.Millisecond)
	}
	other := ChallengeIssue(store, "bob")
	if other.Error != nil {
		t.Fatal(other.Error)
	}
	if count := len(ChallengeOutstanding(store, "alice")); count != MaxOutstanding {
		t.Fatalf("outstanding challenges = %d", count)
	}
	if ChallengeTake(store, ChallengeKey("alice", issued[0])) || ChallengeTake(store, ChallengeKey("alice", issued[1])) {
		t.Fatal("the oldest challenges beyond the bound must be gone")
	}
	if !ChallengeTake(store, ChallengeKey("alice", issued[len(issued)-1])) {
		t.Fatal("the newest challenge must be kept")
	}
	if len(ChallengeOutstanding(store, "bob")) != 1 {
		t.Fatal("another account's challenges must not count")
	}
}

func TestContractChallengeExpiryAndPruning(t *testing.T) {
	now := time.Now()
	nonce := []byte{0, 1, 2, 255}
	store := NewChallengeStore(time.Minute)
	store.ByUser["expired"] = Challenge{User: "u", ExpiresAt: now.Add(-time.Nanosecond)}
	store.ByUser["equal"] = Challenge{User: "u", ExpiresAt: now}
	store.ByUser["future"] = Challenge{User: "u", ExpiresAt: now.Add(time.Nanosecond)}
	challengePrune(store, now)
	if len(store.ByUser) != 2 {
		t.Fatalf("wrong pruning boundary: %#v", store.ByUser)
	}
	if _, found := store.ByUser["expired"]; found {
		t.Fatal("pruning retained an expired challenge")
	}
	key := ChallengeKey("alice", nonce)
	store.ByUser[key] = Challenge{User: "alice", Nonce: nonce, ExpiresAt: now.Add(-time.Hour)}
	if preview := challengePeekBase64(store, "alice"); preview.Found {
		t.Fatal("preview exposed an expired nonce")
	}
	if len(ChallengeOutstanding(store, "alice")) != 0 {
		t.Fatal("an expired challenge was outstanding")
	}
	if _, found := store.ByUser[key]; found {
		t.Fatal("reading challenges must remove expired ones")
	}
	store.ByUser[key] = Challenge{User: "alice", Nonce: nonce, ExpiresAt: now.Add(-time.Hour)}
	if ChallengeTake(store, key) {
		t.Fatal("an expired challenge was accepted")
	}
	if _, found := store.ByUser[key]; found {
		t.Fatal("taking an expired challenge must delete it")
	}
}

func TestContractChallengeNegativeTTL(t *testing.T) {
	store := NewChallengeStore(-time.Hour)
	issued := ChallengeIssue(store, "alice")
	if issued.Error != nil || len(issued.Nonce) != 32 {
		t.Fatalf("issue changed its negative-TTL behavior: %#v", issued)
	}
	if challengePeekBase64(store, "alice").Found || len(ChallengeOutstanding(store, "alice")) != 0 ||
		ChallengeTake(store, ChallengeKey("alice", issued.Nonce)) {
		t.Fatal("negative-TTL nonce remained valid")
	}
}

func TestContractChallengeConcurrentSingleUse(t *testing.T) {
	store := NewChallengeStore(time.Minute)
	issued := ChallengeIssue(store, "alice")
	if issued.Error != nil {
		t.Fatal(issued.Error)
	}
	key := ChallengeKey("alice", issued.Nonce)
	var accepted atomic.Int64
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if ChallengeTake(store, key) {
				accepted.Add(1)
			}
		}()
	}
	workers.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("single-use nonce was accepted %d times", accepted.Load())
	}
}
