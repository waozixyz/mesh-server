package main

import (
	"context"
	"reflect"
)

type Context = context.Context

type CancelFunc = context.CancelFunc

type Cancellation struct {
	Value  Context
	Cancel CancelFunc
}

type FunctionValue = reflect.Value

func contextCanceledRaw() Error {
	return context.Canceled
}

func contextDeadlineExceededRaw() Error {
	return context.DeadlineExceeded
}

func contextWithCancelRaw(Value Context) Cancellation {
	var result Cancellation
	result.Value, result.Cancel = context.WithCancel(Value)
	return result
}

func contextWithTimeoutRaw(Value Context, Duration Duration) Cancellation {
	var result Cancellation
	result.Value, result.Cancel = context.WithTimeout(Value, Duration)
	return result
}

func contextBackground() Context {
	return context.Background()
}

func contextCanceled() Error {
	return contextCanceledRaw()
}

func contextDeadlineExceeded() Error {
	return contextDeadlineExceededRaw()
}

func contextDone(value Context) any {
	return value.Done()
}

func contextWithCancel(value Context) Cancellation {
	return contextWithCancelRaw(value)
}

func contextWithTimeout(value Context, duration Duration) Cancellation {
	return contextWithTimeoutRaw(value, duration)
}

func contextCancel(callback CancelFunc) {
	var arguments []FunctionValue
	reflect.ValueOf(callback).Call(arguments)
}
