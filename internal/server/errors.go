package server

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mario713/pimodash/internal/errs"
)

const internalMessage = "internal error"

type internalError struct {
	cause error
}

func (e internalError) Error() string {
	return e.cause.Error()
}

func (e internalError) Unwrap() error {
	return e.cause
}

func (e internalError) GRPCStatus() *status.Status {
	return status.New(codes.Internal, internalMessage)
}

func statusError(err error) error {
	code := statusCode(err)
	if code == codes.Internal {
		return internalError{cause: err}
	}
	return status.Error(code, err.Error())
}

func statusCode(err error) codes.Code {
	switch {
	case errors.Is(err, errs.ErrInvalidArgument):
		return codes.InvalidArgument
	case errors.Is(err, errs.ErrNotFound):
		return codes.NotFound
	case errors.Is(err, errs.ErrFailedPrecondition):
		return codes.FailedPrecondition
	case errors.Is(err, errs.ErrResourceExhausted):
		return codes.ResourceExhausted
	case errors.Is(err, errs.ErrUnavailable):
		return codes.Unavailable
	case errors.Is(err, context.Canceled):
		return codes.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return codes.DeadlineExceeded
	}
	return codes.Internal
}
