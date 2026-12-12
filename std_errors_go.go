package main

import "errors"

func errorsMessageRaw(Error Error) string {
	return Error.Error()
}

func errorsNew(message string) Error {
	return errors.New(message)
}

func errorsIs(err Error, target Error) bool {
	return errors.Is(err, target)
}

func errorsMessage(err Error) string {
	return errorsMessageRaw(err)
}
