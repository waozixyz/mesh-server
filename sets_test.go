package main

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

type Random = rand.Rand

type Source = rand.Source

func setsTestCheck(test *Test, raw string) {
	values := strings.Split(raw, ",")
	var environment StringSet
	var normalized StringSet
	var value_0 = &environment
	if (*value_0) == nil {
		(*value_0) = make(StringSet)
	}
	var value_1 = &normalized
	if (*value_1) == nil {
		(*value_1) = make(StringSet)
	}
	for _, value := range values {
		item := strings.TrimSpace(value)
		if item != "" {
			var value_2 = &environment
			value_3 := item
			value_4 := true
			if (*value_2) == nil {
				(*value_2) = make(StringSet)
			}
			(*value_2)[value_3] = value_4
			var value_5 = &normalized
			value_6 := strings.ToLower(item)
			value_8 := true
			if (*value_5) == nil {
				(*value_5) = make(StringSet)
			}
			(*value_5)[value_6] = value_8
		}
	}
	got_environment := setsFromEnvironment(raw)
	if !reflect.DeepEqual(got_environment, environment) {
		arguments := [3]any{raw, got_environment, environment}
		testingTestFatalf(test, "environment set %q: got %#v, want %#v", arguments[:3:3])
	}
	got_normalized := setsNormalize(values)
	if !reflect.DeepEqual(got_normalized, normalized) {
		arguments := [3]any{raw, got_normalized, normalized}
		testingTestFatalf(test, "normalized set %q: got %#v, want %#v", arguments[:3:3])
	}
}

func setsTestContractStringSets(test *Test) {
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
			value_1 := &(data[index])
			(*value_1) = alphabet[rng.Intn(15)]
			index++
		}
		setsTestCheck(test, string(data))
	}
	var none []string
	var empty StringSet
	var value_3 = &empty
	if (*value_3) == nil {
		(*value_3) = make(StringSet)
	}
	if !reflect.DeepEqual(setsNormalize(none), empty) {
		testingTestFatal(test, "nil input must return an allocated empty set")
	}
}

func TestContractStringSets(export_arg_0 *testing.T) {
	setsTestContractStringSets(export_arg_0)
}

var SetsTestTable0 = [14]uint8{98, 97, 100, 255, 44, 32, 98, 97, 100, 255, 44, 32, 254, 32}

var SetsTestTable1 = [15]uint8{32, 65, 97, 66, 98, 44, 9, 13, 10, 95, 45, 46, 0, 255, 254}
