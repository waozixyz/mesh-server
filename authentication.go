package main

type VerifySignature func([]byte, []byte, []byte) bool

type AuthenticationResult struct {
	Status  int
	Message string
	Error   Error
}

type ConvertError func(AuthenticationResult) Error

func authenticationFailure(status int, message string) AuthenticationResult {
	var result AuthenticationResult
	result.Status = status
	result.Message = message
	return result
}

func authenticationNativeFailure(err Error) AuthenticationResult {
	var result AuthenticationResult
	result.Error = err
	return result
}
