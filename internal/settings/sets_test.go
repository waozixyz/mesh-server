package settings

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

type Random = rand.Rand

type Source = rand.Source

func setsTestCheck(test *testing.T, raw string) {
	values := strings.Split(raw, ",")
	var environment StringSet
	var normalized StringSet
	if environment == nil {
		environment = make(StringSet)
	}
	if normalized == nil {
		normalized = make(StringSet)
	}
	for _, value := range values {
		item := strings.TrimSpace(value)
		if item != "" {
			if environment == nil {
				environment = make(StringSet)
			}
			environment[item] = true
			if normalized == nil {
				normalized = make(StringSet)
			}
			normalized[strings.ToLower(item)] = true
		}
	}
	gotEnvironment := SetsFromEnvironment(raw)
	if !reflect.DeepEqual(gotEnvironment, environment) {
		arguments := [3]any{raw, gotEnvironment, environment}
		test.Fatalf("environment set %q: got %#v, want %#v", arguments[:3:3]...)
	}
	gotNormalized := SetsNormalize(values)
	if !reflect.DeepEqual(gotNormalized, normalized) {
		arguments := [3]any{raw, gotNormalized, normalized}
		test.Fatalf("normalized set %q: got %#v, want %#v", arguments[:3:3]...)
	}
}

func setsTestContractStringSets(test *testing.T) {
	cases := [5]string{"", ",,,", " A,a,A , B ", "\t app \r\n,other", " 雪 ,Σ,İ,K"}
	for _, input := range cases {
		setsTestCheck(test, input)
	}
	malformed := SetsTestTable0
	setsTestCheck(test, string(malformed[:14:14]))
	rng := rand.New(rand.NewSource(int64(827)))
	alphabet := SetsTestTable1
	for sample := int64(1); sample <= 1000; sample++ {
		data := make([]byte, int(rng.Intn(100)))
		var index int64 = 0
		for index < int64(len(data)) {
			data[index] = alphabet[rng.Intn(15)]
			index++
		}
		setsTestCheck(test, string(data))
	}
	var none []string
	empty := make(StringSet)
	if !reflect.DeepEqual(SetsNormalize(none), empty) {
		test.Fatal("nil input must return an allocated empty set")
	}
}

func TestContractStringSets(t *testing.T) {
	setsTestContractStringSets(t)
}

var SetsTestTable0 = [14]uint8{98, 97, 100, 255, 44, 32, 98, 97, 100, 255, 44, 32, 254, 32}

var SetsTestTable1 = [15]uint8{32, 65, 97, 66, 98, 44, 9, 13, 10, 95, 45, 46, 0, 255, 254}
