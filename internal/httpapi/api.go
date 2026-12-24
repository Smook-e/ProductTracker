// Package httpapi is the HTTP interface, described by Huma. Interactive docs
// are served at /docs and the OpenAPI document at /openapi.json.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/Smook-e/ProductTracker/internal/auth"
	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/store"
)

// Store is the data the API needs.
type Store interface {
	CreateUser(ctx context.Context, user store.NewUser) (store.User, error)
	User(ctx context.Context, id int32) (store.User, error)
	UserByLogin(ctx context.Context, login string) (store.User, error)
	UpdateUser(ctx context.Context, update store.UserUpdate) (store.User, error)
	DeleteUser(ctx context.Context, id int32) ([]string, error)
	ListProducts(ctx context.Context) ([]store.Product, error)
	ListUserProducts(ctx context.Context, userID int32) ([]store.Product, error)
	Product(ctx context.Context, id int32) (store.Product, error)
	ProductByURL(ctx context.Context, url string) (store.Product, error)
	Untrack(ctx context.Context, userID, productID int32) (string, error)
}

// Queue hands scrape requests to the worker.
type Queue interface {
	EnqueueScrape(ctx context.Context, url string, userID int32) error
}

// Deps is everything the handlers depend on.
type Deps struct {
	Store       Store
	Cache       cache.Cache
	Queue       Queue
	Tokens      *auth.Tokens
	CacheTTL    time.Duration
	CORSOrigins []string
}

type server struct{ Deps }

const securityScheme = "OAuth2PasswordBearer"

// authenticated marks an operation as needing a bearer token.
var authenticated = []map[string][]string{{securityScheme: {}}}

// New returns the HTTP handler of the whole service.
func New(deps Deps) http.Handler {
	s := &server{deps}

	router := chi.NewRouter()
	router.Use(
		middleware.Recoverer,
		cors.Handler(cors.Options{
			AllowedOrigins:   deps.CORSOrigins,
			AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"*"},
			AllowCredentials: true,
		}),
		// Clients of the Python API used /products/ and /users/.
		middleware.StripSlashes,
	)

	config := huma.DefaultConfig("ProductTracker API", "2.0.0")
	config.CreateHooks = nil // do not add "$schema" fields to responses
	config.DocsRenderer = huma.DocsRendererSwaggerUI
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		securityScheme: {
			Type: "oauth2",
			Flows: &huma.OAuthFlows{
				Password: &huma.OAuthFlow{TokenURL: "/auth/login", Scopes: map[string]string{}},
			},
		},
	}
	api := humachi.New(router, config)
	api.UseMiddleware(s.authenticate(api))

	huma.Register(api, huma.Operation{
		OperationID: "root", Method: http.MethodGet, Path: "/", Summary: "Health check",
	}, func(context.Context, *struct{}) (*messageOutput, error) {
		return message("Hello World!"), nil
	})
	s.registerUsers(api)
	s.registerProducts(api)
	return router
}

type messageOutput struct {
	Body struct {
		Message string `json:"message"`
	}
}

func message(text string) *messageOutput {
	out := &messageOutput{}
	out.Body.Message = text
	return out
}

type userKey struct{}

func userID(ctx context.Context) int32 {
	id, _ := ctx.Value(userKey{}).(int32)
	return id
}

func (s *server) authenticate(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if len(ctx.Operation().Security) == 0 {
			next(ctx)
			return
		}
		deny := func(detail string) {
			ctx.SetHeader("WWW-Authenticate", "Bearer")
			if err := huma.WriteErr(api, ctx, http.StatusUnauthorized, detail); err != nil {
				slog.ErrorContext(ctx.Context(), "writing response", "error", err)
			}
		}
		scheme, token, _ := strings.Cut(ctx.Header("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || token == "" {
			deny("Not authenticated")
			return
		}
		id, err := s.Tokens.Parse(token)
		if err != nil {
			deny(err.Error())
			return
		}
		next(huma.WithValue(ctx, userKey{}, id))
	}
}

// internal logs err and hides its details from the client.
func internal(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "request failed", "error", err)
	return huma.Error500InternalServerError("Internal server error")
}
