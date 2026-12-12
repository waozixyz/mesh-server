package main

import "reflect"

type Channel = reflect.Value

type ElementType = reflect.Type

type Direction = reflect.ChanDir

func channelBothDirections() Direction {
	return reflect.BothDir
}

func channelNew(element any, capacity int) Channel {
	return reflect.MakeChan(reflect.ChanOf(channelBothDirections(), reflect.TypeOf(element)), int(capacity))
}

func channelInterface(channel Channel) any {
	return channel.Interface()
}

func channelTrySend(channel Channel, value any) bool {
	return channel.TrySend(reflect.ValueOf(value))
}

func channelClose(channel Channel) {
	channel.Close()
}
