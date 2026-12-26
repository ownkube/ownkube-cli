package ux

import (
	"errors"
	"net/http"

	"github.com/ownkube/okctl/internal/client"
)

// Refusal turns a request the API refused on purpose (bad input, a conflict,
// or a feature not offered for this resource yet) into its plain message,
// so the user reads "That is not available for this database yet." instead
// of a status code and an error code. Any other error
// is returned unchanged.
func Refusal(err error) error {
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.Message == "" {
		return err
	}
	switch apiErr.Status {
	case http.StatusBadRequest, http.StatusConflict, http.StatusPreconditionFailed:
		return errors.New(apiErr.Message)
	}
	return err
}
