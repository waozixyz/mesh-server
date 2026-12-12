package main

import "reflect"

type ReflectSelectCase = reflect.SelectCase

type ReflectSelectDir = reflect.SelectDir

type Value = reflect.Value

type SelectResult struct {
	Chosen    int
	Value     Value
	ReceiveOK bool
}

func selectReceiveDirection() ReflectSelectDir {
	return reflect.SelectRecv
}

func selectSetDirection(Value *ReflectSelectCase, Direction ReflectSelectDir) {
	Value.Dir = Direction
}

func selectSetChannel(Value *ReflectSelectCase, Channel Value) {
	Value.Chan = Channel
}

func selectSelectRaw(Cases []ReflectSelectCase) SelectResult {
	var result SelectResult
	result.Chosen, result.Value, result.ReceiveOK = reflect.Select(Cases)
	return result
}

func selectReceive(channel any) ReflectSelectCase {
	var value ReflectSelectCase
	selectSetDirection(&value, selectReceiveDirection())
	selectSetChannel(&value, reflect.ValueOf(channel))
	return value
}

func selectSelect(cases []ReflectSelectCase) SelectResult {
	return selectSelectRaw(cases)
}
