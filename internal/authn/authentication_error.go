package authn

import (
	"errors"
	"log/slog"
	"net/http"

	"mesh/internal/transport"
)

type AuthError struct {
	Status  int
	Message string
}

func AuthenticationErrorMessage(err AuthError) string {
	return err.Message
}

func (err AuthError) Error() string {
	return AuthenticationErrorMessage(err)
}

func AuthenticationErrorConvert(result AuthenticationResult) error {
	if result.Error != nil {
		return result.Error
	}
	if result.Status != 0 {
		var err AuthError
		err.Status = result.Status
		err.Message = result.Message
		return error(err)
	}
	return nil
}

func AuthenticationErrorRespond(writer http.ResponseWriter, counters **transport.ServerMetrics, err error) {
	var failure AuthError
	if errors.As(err, any(&failure)) {
		transport.MetricsRecordAuthFailure(*(counters), failure.Status, failure.Message)
		transport.WriteError(writer, failure.Status, failure.Message)
		return
	}
	slog.Error("auth", "error", err)
	transport.MetricsRecordAuthFailure(*(counters), 500, "authentication failed")
	transport.WriteError(writer, 500, "authentication failed")
}
