package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	authpb "github.com/cs3org/go-cs3apis/cs3/auth/provider/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	"github.com/owncloud/reva/v2/pkg/token/manager/jwt"

	"github.com/owncloud/ocis/v2/ocis-pkg/account"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
)

func TestExtractAccountUUID_RejectsBadTokens(t *testing.T) {
	tokenManager, err := jwt.New(map[string]any{"secret": "secret"})
	if err != nil {
		t.Fatal(err)
	}
	// a valid token without a scope that covers the requested path
	unscoped, err := tokenManager.MintToken(context.Background(), &userpb.User{Id: &userpb.UserId{OpaqueId: "u"}}, map[string]*authpb.Scope{})
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		token string
		code  int
	}{
		"invalid":        {"not-a-jwt", http.StatusUnauthorized},
		"scope mismatch": {unscoped, http.StatusForbidden},
	} {
		called := false
		h := ExtractAccountUUID(account.Logger(log.NopLogger()), account.JWTSecret("secret"))(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }),
		)

		req := httptest.NewRequest(http.MethodPost, "/web/extensions", nil)
		req.Header.Set("x-access-token", tc.token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if called {
			t.Fatalf("%s: next handler must not be called", name)
		}
		if rec.Code != tc.code {
			t.Fatalf("%s: expected status %d, got %d", name, tc.code, rec.Code)
		}
	}
}
