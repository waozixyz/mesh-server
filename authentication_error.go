package main

import (
	"errors"
	"log/slog"
)

type AuthError struct {
	Status  int
	Message string
}

func authenticationErrorMessage(err AuthError) string {
	return err.Message
}

func (receiver AuthError) Error() string {
	return authenticationErrorMessage(receiver)
}

func authenticationErrorConvert(result AuthenticationResult) Error {
	if result.Error != nil {
		return result.Error
	}
	if result.Status != 0 {
		var err AuthError
		err.Status = result.Status
		err.Message = result.Message
		return Error(err)
	}
	return nil
}

func authenticationErrorRespond(writer ResponseWriter, counters **ServerMetrics, err Error) {
	var failure AuthError
	if errors.As(err, any(&failure)) {
		metricsRecordAuthFailure(*(counters), failure.Status, failure.Message)
		responseError(writer, failure.Status, failure.Message)
		return
	}
	slog.Error("auth", "error", err)
	metricsRecordAuthFailure(*(counters), 500, "authentication failed")
	responseError(writer, 500, "authentication failed")
}
