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

func errorsUnwrap(err Error) Error {
	return errors.Unwrap(err)
}

func errorsMessage(err Error) string {
	return errorsMessageRaw(err)
}
