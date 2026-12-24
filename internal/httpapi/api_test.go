package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smook-e/ProductTracker/internal/auth"
	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/store"
)

// fakeStore keeps just enough state for the handlers.
type fakeStore struct {
	users    map[int32]store.User
	products []store.Product
	update   store.UserUpdate
	deleted  []int32
	err      error
	lists    int
}

func (f *fakeStore) CreateUser(_ context.Context, u store.NewUser) (store.User, error) {
	if f.err != nil {
		return store.User{}, f.err
	}
	user := store.User{ID: int32(len(f.users) + 1), Username: u.Username, Email: u.Email,
		PhoneNumber: u.PhoneNumber, PasswordHash: u.PasswordHash, NotificationChannel: u.NotificationChannel}
	f.users[user.ID] = user
	return user, nil
}

func (f *fakeStore) User(_ context.Context, id int32) (store.User, error) {
	if u, ok := f.users[id]; ok {
		return u, nil
	}
	return store.User{}, store.ErrNotFound
}

func (f *fakeStore) UserByLogin(_ context.Context, login string) (store.User, error) {
	for _, u := range f.users {
		if u.Username == login || (u.Email != nil && *u.Email == login) {
			return u, nil
		}
	}
	return store.User{}, store.ErrNotFound
}

func (f *fakeStore) UpdateUser(_ context.Context, u store.UserUpdate) (store.User, error) {
	f.update = u
	return f.users[u.ID], f.err
}

func (f *fakeStore) DeleteUser(_ context.Context, id int32) ([]string, error) {
	f.deleted = append(f.deleted, id)
	return []string{"u1"}, f.err
}

func (f *fakeStore) ListProducts(context.Context) ([]store.Product, error) {
	f.lists++
	return f.products, f.err
}

func (f *fakeStore) ListUserProducts(context.Context, int32) ([]store.Product, error) {
	return f.products, f.err
}

func (f *fakeStore) Product(_ context.Context, id int32) (store.Product, error) {
	for _, p := range f.products {
		if p.ID == id {
			return p, f.err
		}
	}
	return store.Product{}, store.ErrNotFound
}

func (f *fakeStore) ProductByURL(_ context.Context, url string) (store.Product, error) {
	for _, p := range f.products {
		if p.URL == url {
			return p, f.err
		}
	}
	return store.Product{}, store.ErrNotFound
}

func (f *fakeStore) Untrack(_ context.Context, _, id int32) (string, error) {
	p, err := f.Product(context.Background(), id)
	return p.URL, err
}

type memoryCache map[string][]byte

func (m memoryCache) Get(_ context.Context, key string) ([]byte, bool) {
	v, ok := m[key]
	return v, ok
}
func (m memoryCache) Set(_ context.Context, key string, v []byte, _ time.Duration) { m[key] = v }
func (m memoryCache) Delete(_ context.Context, keys ...string) {
	for _, k := range keys {
		delete(m, k)
	}
}

type fakeQueue struct {
	urls  []string
	users []int32
	err   error
}

func (f *fakeQueue) EnqueueScrape(_ context.Context, url string, userID int32) error {
	f.urls, f.users = append(f.urls, url), append(f.users, userID)
	return f.err
}

const productURL = "https://hardwaremarket.net/product/ssd"

type fixture struct {
	t       *testing.T
	store   *fakeStore
	cache   memoryCache
	queue   *fakeQueue
	tokens  *auth.Tokens
	handler http.Handler
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	tokens, err := auth.NewTokens("test-secret-key-that-is-32-bytes!!", "HS256", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		t: t,
		store: &fakeStore{
			users:    map[int32]store.User{},
			products: []store.Product{{ID: 5, Title: "SSD", URL: productURL, Prices: []store.PricePoint{{Price: 100}}}},
		},
		cache:  memoryCache{},
		queue:  &fakeQueue{},
		tokens: tokens,
	}
	f.handler = New(Deps{Store: f.store, Cache: f.cache, Queue: f.queue, Tokens: tokens,
		CacheTTL: time.Minute, CORSOrigins: []string{"http://localhost"}})
	return f
}

// do sends a request. userID 0 means no token.
func (f *fixture) do(method, path, body string, userID int32, headers ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID != 0 {
		token, err := f.tokens.Issue(userID, "g")
		if err != nil {
			f.t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func (f *fixture) login(username, password string) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}, "grant_type": {"password"}}
	return f.do("POST", "/auth/login", form.Encode(), 0, "Content-Type", "application/x-www-form-urlencoded")
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int, contains ...string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	for _, s := range contains {
		if !strings.Contains(rec.Body.String(), s) {
			t.Errorf("body %s does not contain %s", rec.Body, s)
		}
	}
}

func TestRegisterAndLogin(t *testing.T) {
	f := newFixture(t)
	rec := f.do("POST", "/users/", `{"username":"g","password":"long-password","email":"G@Example.COM","phone_number":null}`, 0)
	expect(t, rec, http.StatusCreated, `"email":"G@example.com"`, `"phone_number":null`)
	if body := rec.Body.String(); strings.Contains(body, "password") || strings.Contains(body, "$schema") {
		t.Errorf("unexpected fields: %s", body)
	}

	rec = f.login("g", "long-password")
	expect(t, rec, http.StatusOK, `"token_type":"bearer"`)
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	expect(t, f.do("GET", "/users/me", "", 0, "Authorization", "Bearer "+token.AccessToken), http.StatusOK, `"username":"g"`)

	expect(t, f.login("G@example.com", "long-password"), http.StatusOK)
	expect(t, f.login("g", "wrong-password"), http.StatusBadRequest, "Invalid credentials")
	expect(t, f.login("nobody", "long-password"), http.StatusBadRequest, "Invalid credentials")
	expect(t, f.login("g", ""), http.StatusUnprocessableEntity)
}

func TestRegisterValidation(t *testing.T) {
	f := newFixture(t)
	for _, body := range []string{
		`{"password":"long-password"}`,
		`{"username":"g","password":"short"}`,
		`{"username":"g","password":"long-password","email":"not-an-email"}`,
		`{"username":"g","password":"long-password","email":"Bob <bob@x.com>"}`,
		`{"username":"g","password":"long-password","notification_channel":"pigeon"}`,
		`{"username":"g","password_hash":"long-password"}`,
	} {
		expect(t, f.do("POST", "/users", body, 0), http.StatusUnprocessableEntity)
	}
	f.store.err = store.ErrEmailTaken
	expect(t, f.do("POST", "/users", `{"username":"g","password":"long-password"}`, 0),
		http.StatusBadRequest, "Email already registered")
}

func TestUpdateMe(t *testing.T) {
	f := newFixture(t)
	expect(t, f.do("PUT", "/users/me", `{"email":null,"notification_channel":"sms"}`, 3), http.StatusOK)
	u := f.store.update
	if u.ID != 3 || u.Username != nil || !u.SetEmail || u.Email != nil || u.SetPhone || !u.SetChannel || *u.NotificationChannel != "sms" {
		t.Errorf("unexpected update: %+v", u)
	}
	for _, body := range []string{`{"email":"nope"}`, `{"notification_channel":"pigeon"}`, `{"username":""}`, `{"phone_number":5}`} {
		expect(t, f.do("PUT", "/users/me", body, 3), http.StatusUnprocessableEntity)
	}
}

func TestDeleteMe(t *testing.T) {
	f := newFixture(t)
	f.cache[cache.ListKey], f.cache[cache.URLKey("u1")] = []byte("[]"), []byte("{}")
	expect(t, f.do("DELETE", "/users/me", "", 3), http.StatusNoContent)
	if !slices.Equal(f.store.deleted, []int32{3}) || len(f.cache) != 0 {
		t.Errorf("deleted %v, cache %v", f.store.deleted, f.cache)
	}
}

func TestProtectedRoutesNeedToken(t *testing.T) {
	f := newFixture(t)
	for _, route := range [][2]string{
		{"GET", "/users/me"}, {"PUT", "/users/me"}, {"DELETE", "/users/me"},
		{"POST", "/products"}, {"GET", "/products/me"}, {"DELETE", "/products/me/5"},
	} {
		for _, header := range []string{"", "Bearer garbage", "Basic abc"} {
			rec := f.do(route[0], route[1], "", 0, "Authorization", header)
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s %s with %q: status %d", route[0], route[1], header, rec.Code)
			}
		}
	}
}

func TestRemovedRoutes(t *testing.T) {
	f := newFixture(t)
	for _, route := range [][2]string{{"GET", "/users"}, {"DELETE", "/users/1"}, {"DELETE", "/products/5"}} {
		rec := f.do(route[0], route[1], "", 1)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: status %d", route[0], route[1], rec.Code)
		}
	}
}

func TestListProductsIsCached(t *testing.T) {
	f := newFixture(t)
	for range 2 {
		expect(t, f.do("GET", "/products/", "", 0), http.StatusOK, `"title":"SSD"`, `"price":100`)
	}
	if f.store.lists != 1 {
		t.Errorf("store queried %d times", f.store.lists)
	}
}

func TestEmptyListIsArray(t *testing.T) {
	f := newFixture(t)
	f.store.products = nil
	for _, path := range []string{"/products", "/products/me"} {
		rec := f.do("GET", path, "", 1)
		expect(t, rec, http.StatusOK)
		if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
			t.Errorf("%s returned %s", path, got)
		}
	}
}

func TestGetProduct(t *testing.T) {
	f := newFixture(t)
	expect(t, f.do("GET", "/products/5", "", 0), http.StatusOK, `"id":5`)
	expect(t, f.do("GET", "/products/6", "", 0), http.StatusNotFound)
	expect(t, f.do("GET", "/products/abc", "", 0), http.StatusUnprocessableEntity)
}

func TestGetProductByURL(t *testing.T) {
	f := newFixture(t)
	query := "/products/by-url?url=" + url.QueryEscape(productURL)
	expect(t, f.do("GET", query, "", 0), http.StatusOK, `"id":5`)
	if _, ok := f.cache[cache.URLKey(productURL)]; !ok {
		t.Error("response not cached")
	}
	expect(t, f.do("GET", "/products/by-url?url="+url.QueryEscape(productURL+"x"), "", 0), http.StatusNotFound)
	expect(t, f.do("GET", "/products/by-url?url="+url.QueryEscape("http://localhost/x"), "", 0), http.StatusUnprocessableEntity)
	expect(t, f.do("GET", "/products/by-url", "", 0), http.StatusUnprocessableEntity)
}

func TestTrackProduct(t *testing.T) {
	f := newFixture(t)
	expect(t, f.do("POST", "/products", `{"url":"https://www.amazon.eg/x/dp/B01/ref=1"}`, 7), http.StatusAccepted)
	if !slices.Equal(f.queue.urls, []string{"https://www.amazon.eg/dp/B01"}) || f.queue.users[0] != 7 {
		t.Errorf("queued %v for %v", f.queue.urls, f.queue.users)
	}

	expect(t, f.do("POST", "/products", `{"url":"http://169.254.169.254/"}`, 7), http.StatusUnprocessableEntity)
	if len(f.queue.urls) != 1 {
		t.Error("unsupported URL was queued")
	}

	f.queue.err = errors.New("redis: secret detail")
	rec := f.do("POST", "/products", `{"url":"`+productURL+`"}`, 7)
	expect(t, rec, http.StatusServiceUnavailable)
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Error("internal error leaked")
	}
}

func TestUntrackProduct(t *testing.T) {
	f := newFixture(t)
	f.cache[cache.URLKey(productURL)] = []byte("{}")
	expect(t, f.do("DELETE", "/products/me/5", "", 1), http.StatusNoContent)
	if len(f.cache) != 0 {
		t.Error("cache not invalidated")
	}
	expect(t, f.do("DELETE", "/products/me/6", "", 1), http.StatusNotFound)
}

func TestInternalErrorsAreHidden(t *testing.T) {
	f := newFixture(t)
	f.store.err = errors.New("pq: secret detail")
	rec := f.do("GET", "/products", "", 0)
	expect(t, rec, http.StatusInternalServerError)
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Errorf("leaked: %s", rec.Body)
	}
}

func TestDocs(t *testing.T) {
	f := newFixture(t)
	expect(t, f.do("GET", "/docs", "", 0), http.StatusOK, "swagger-ui")
	expect(t, f.do("GET", "/openapi.json", "", 0), http.StatusOK,
		"OAuth2PasswordBearer", "/products/me/{product_id}", "Username or email")
}

func TestCORS(t *testing.T) {
	f := newFixture(t)
	rec := f.do("OPTIONS", "/products", "", 0, "Origin", "http://localhost", "Access-Control-Request-Method", "POST")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost" {
		t.Errorf("allowed origin %q", got)
	}
}
