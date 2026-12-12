package authn

type VerifySignature func([]byte, []byte, []byte) bool

type AuthenticationResult struct {
	Status  int
	Message string
	Error   error
}

type ConvertError func(AuthenticationResult) error

func AuthenticationFailure(status int, message string) AuthenticationResult {
	var result AuthenticationResult
	result.Status = status
	result.Message = message
	return result
}

func AuthenticationNativeFailure(err error) AuthenticationResult {
	var result AuthenticationResult
	result.Error = err
	return result
}
