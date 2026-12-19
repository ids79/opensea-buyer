package render

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"opensea-buyer/pkg/logger"
)

type Err struct {
	Error string `json:"error"`
}

func Error(ctx context.Context, err error, message string) error {
	ctxErr, ok := ctx.Value(logger.ContextErrKey{}).(*error)
	if ok {
		*ctxErr = fmt.Errorf("%s: %w", message, err)
	}

	err = unpack(err)

	return fmt.Errorf("%s: %w", message, err)
}

func ErrorJSON(ctx context.Context, w http.ResponseWriter, err error, status int, message string) {
	err = Error(ctx, err, message)

	JSON(w, Err{Error: err.Error()}, status)
}

func unpack(err error) error {
	for {
		e := errors.Unwrap(err)
		if e == nil {
			break
		}

		err = e
	}

	return err
}
