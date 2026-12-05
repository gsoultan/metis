package platformteam_test

import (
	"context"

	"github.com/google/uuid"

	pkgauth "github.com/gsoultan/metis/internal/pkg/auth"
	"github.com/gsoultan/metis/server/domains/entities"
)

// signedInAs is a request from the account, as the transport leaves it.
func signedInAs(id uuid.UUID, username string) context.Context {
	return context.WithValue(context.Background(), pkgauth.UserContextKey, entities.User{ID: id, Username: username})
}
