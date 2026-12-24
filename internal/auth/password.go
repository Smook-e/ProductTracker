// Package auth hashes passwords and issues access tokens.
package auth

import (
	"sync"

	"github.com/alexedwards/argon2id"
)

// These match the defaults of the argon2-cffi library behind the old
// Python service, so hashes are interchangeable.
var argonParams = &argon2id.Params{
	Memory:      64 * 1024,
	Iterations:  3,
	Parallelism: 4,
	SaltLength:  16,
	KeyLength:   32,
}

// HashPassword returns an Argon2id hash in PHC string format.
func HashPassword(password string) (string, error) {
	return argon2id.CreateHash(password, argonParams)
}

// VerifyPassword reports whether password matches hash.
func VerifyPassword(password, hash string) (bool, error) {
	return argon2id.ComparePasswordAndHash(password, hash)
}

var dummyHash = sync.OnceValue(func() string {
	hash, err := HashPassword("dummy_password")
	if err != nil {
		panic(err)
	}
	return hash
})

// FakeVerify costs as much as a real verification. Call it when a login names
// an unknown user, so response time does not reveal which accounts exist.
func FakeVerify(password string) {
	_, _ = VerifyPassword(password, dummyHash())
}
