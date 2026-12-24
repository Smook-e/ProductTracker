package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Smook-e/ProductTracker/internal/auth"
	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/store"
)

// UserBody is a user as returned by the API. It never includes the hash.
type UserBody struct {
	ID                  int32     `json:"id"`
	Username            string    `json:"username"`
	Email               *string   `json:"email"`
	PhoneNumber         *string   `json:"phone_number"`
	NotificationChannel *string   `json:"notification_channel"`
	CreatedAt           time.Time `json:"created_at"`
}

type userOutput struct{ Body UserBody }

func userResponse(u store.User) *userOutput {
	return &userOutput{UserBody{
		ID: u.ID, Username: u.Username, Email: u.Email, PhoneNumber: u.PhoneNumber,
		NotificationChannel: u.NotificationChannel, CreatedAt: u.CreatedAt,
	}}
}

type registerInput struct {
	Body struct {
		Username            string  `json:"username" minLength:"1" maxLength:"64"`
		Password            string  `json:"password" minLength:"8" maxLength:"128"`
		Email               *string `json:"email,omitempty" format:"email" pattern:"^[^@ <>]+@[^@ <>]+$" patternDescription:"an email address"`
		PhoneNumber         *string `json:"phone_number,omitempty" minLength:"1" maxLength:"32"`
		NotificationChannel *string `json:"notification_channel,omitempty" enum:"email,sms"`
	}
}

type updateInput struct {
	Body struct {
		Username            *string          `json:"username,omitempty" minLength:"1" maxLength:"64"`
		Email               Optional[string] `json:"email,omitempty" format:"email" pattern:"^[^@ <>]+@[^@ <>]+$" patternDescription:"an email address"`
		PhoneNumber         Optional[string] `json:"phone_number,omitempty" minLength:"1" maxLength:"32"`
		NotificationChannel Optional[string] `json:"notification_channel,omitempty" enum:"email,sms"`
	}
}

type loginInput struct {
	RawBody []byte `contentType:"application/x-www-form-urlencoded"`
}

type loginOutput struct {
	Body struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
}

// loginRequestBody documents the OAuth2 password form, which Huma does not
// decode itself.
func loginRequestBody() *huma.RequestBody {
	return &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{
			"application/x-www-form-urlencoded": {Schema: &huma.Schema{
				Type:     huma.TypeObject,
				Required: []string{"username", "password"},
				Properties: map[string]*huma.Schema{
					"username":   {Type: huma.TypeString, Description: "Username or email"},
					"password":   {Type: huma.TypeString, Format: "password"},
					"grant_type": {Type: huma.TypeString},
				},
			}},
		},
	}
}

// normalizeEmail lowercases the domain, as the Python service did before
// saving, so that existing accounts still match.
func normalizeEmail(email *string) *string {
	if email == nil {
		return nil
	}
	if at := strings.LastIndex(*email, "@"); at >= 0 {
		normalized := (*email)[:at] + strings.ToLower((*email)[at:])
		return &normalized
	}
	return email
}

// userError maps store errors to the responses the Python API gave.
func userError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, store.ErrEmailTaken):
		return huma.Error400BadRequest("Email already registered")
	case errors.Is(err, store.ErrPhoneTaken):
		return huma.Error400BadRequest("Phone number already registered")
	case errors.Is(err, store.ErrUsernameTaken):
		return huma.Error400BadRequest("Username already taken")
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("User not found")
	}
	return internal(ctx, err)
}

func (s *server) registerUsers(api huma.API) {
	users := []string{"users"}

	huma.Register(api, huma.Operation{
		OperationID: "register", Method: http.MethodPost, Path: "/users", Tags: users,
		Summary: "Create an account", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusBadRequest},
	}, s.register)

	huma.Register(api, huma.Operation{
		OperationID: "get-me", Method: http.MethodGet, Path: "/users/me", Tags: users,
		Summary: "Get your account", Security: authenticated,
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, s.getMe)

	huma.Register(api, huma.Operation{
		OperationID: "update-me", Method: http.MethodPut, Path: "/users/me", Tags: users,
		Summary: "Update your account", Security: authenticated,
		Description: "Omitted fields are unchanged. Send null to clear an optional field.",
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound},
	}, s.updateMe)

	huma.Register(api, huma.Operation{
		OperationID: "delete-me", Method: http.MethodDelete, Path: "/users/me", Tags: users,
		Summary: "Delete your account", Security: authenticated, DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, s.deleteMe)

	huma.Register(api, huma.Operation{
		OperationID: "login", Method: http.MethodPost, Path: "/auth/login", Tags: []string{"auth"},
		Summary: "Get an access token",
		Errors:  []int{http.StatusBadRequest, http.StatusUnprocessableEntity},
	}, s.login)
	// Set after Register, which describes a RawBody as a binary upload.
	api.OpenAPI().Paths["/auth/login"].Post.RequestBody = loginRequestBody()
}

func (s *server) register(ctx context.Context, in *registerInput) (*userOutput, error) {
	hash, err := auth.HashPassword(in.Body.Password)
	if err != nil {
		return nil, internal(ctx, err)
	}
	user, err := s.Store.CreateUser(ctx, store.NewUser{
		Username:            in.Body.Username,
		Email:               normalizeEmail(in.Body.Email),
		PhoneNumber:         in.Body.PhoneNumber,
		PasswordHash:        hash,
		NotificationChannel: in.Body.NotificationChannel,
	})
	if err != nil {
		return nil, userError(ctx, err)
	}
	return userResponse(user), nil
}

func (s *server) getMe(ctx context.Context, _ *struct{}) (*userOutput, error) {
	user, err := s.Store.User(ctx, userID(ctx))
	if err != nil {
		return nil, userError(ctx, err)
	}
	return userResponse(user), nil
}

func (s *server) updateMe(ctx context.Context, in *updateInput) (*userOutput, error) {
	user, err := s.Store.UpdateUser(ctx, store.UserUpdate{
		ID:                  userID(ctx),
		Username:            in.Body.Username,
		SetEmail:            in.Body.Email.Set,
		Email:               normalizeEmail(in.Body.Email.Value),
		SetPhone:            in.Body.PhoneNumber.Set,
		PhoneNumber:         in.Body.PhoneNumber.Value,
		SetChannel:          in.Body.NotificationChannel.Set,
		NotificationChannel: in.Body.NotificationChannel.Value,
	})
	if err != nil {
		return nil, userError(ctx, err)
	}
	return userResponse(user), nil
}

func (s *server) deleteMe(ctx context.Context, _ *struct{}) (*struct{}, error) {
	urls, err := s.Store.DeleteUser(ctx, userID(ctx))
	if err != nil {
		return nil, userError(ctx, err)
	}
	cache.Invalidate(ctx, s.Cache, urls...)
	return nil, nil
}

func (s *server) login(ctx context.Context, in *loginInput) (*loginOutput, error) {
	form, err := url.ParseQuery(string(in.RawBody))
	if err != nil || form.Get("username") == "" || form.Get("password") == "" {
		return nil, huma.Error422UnprocessableEntity("username and password form fields are required")
	}
	invalid := huma.Error400BadRequest("Invalid credentials")

	user, err := s.Store.UserByLogin(ctx, form.Get("username"))
	if errors.Is(err, store.ErrNotFound) {
		auth.FakeVerify(form.Get("password"))
		return nil, invalid
	}
	if err != nil {
		return nil, internal(ctx, err)
	}
	ok, err := auth.VerifyPassword(form.Get("password"), user.PasswordHash)
	if err != nil {
		return nil, internal(ctx, err)
	}
	if !ok {
		return nil, invalid
	}

	token, err := s.Tokens.Issue(user.ID, user.Username)
	if err != nil {
		return nil, internal(ctx, err)
	}
	out := &loginOutput{}
	out.Body.AccessToken, out.Body.TokenType = token, "bearer"
	return out, nil
}
