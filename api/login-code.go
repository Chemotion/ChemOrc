package api

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gomarten/marten"
)

// LoginCodePath hands out a login code (to a client that has the token).
const LoginCodePath = "/api/auth/login-code"

// LoginCodeTTL is how long a login code can be used.
const LoginCodeTTL = 2 * time.Minute

// loginCode is the code that signs a browser in: the program that opens the
// browser gets the address as an argument, which every user of the machine
// can read in the process list. A code is worth nothing after its first use,
// the token would be until it expires. One at a time; a new one replaces it.
var loginCode struct {
	sync.Mutex
	code   string
	issued time.Time
}

// NewLoginCode returns a fresh login code.
func NewLoginCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("secure random source unavailable, refusing to issue a login code: %w", err)
	}
	loginCode.Lock()
	defer loginCode.Unlock()
	loginCode.code, loginCode.issued = fmt.Sprintf("%x", b), authNow()
	return loginCode.code, nil
}

// useLoginCode reports whether code is the current login code, and ends it.
func useLoginCode(code string) bool {
	loginCode.Lock()
	defer loginCode.Unlock()
	if loginCode.code == "" || subtle.ConstantTimeCompare([]byte(code), []byte(loginCode.code)) != 1 {
		return false
	}
	fresh := authNow().Sub(loginCode.issued) <= LoginCodeTTL
	loginCode.code = ""
	return fresh
}

// LoginCodeAnswer is the answer of LoginCodePath.
type LoginCodeAnswer struct {
	Code string `json:"code"`
}

func handleLoginCode(c *marten.Ctx) error {
	code, err := NewLoginCode()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.JSON(http.StatusOK, LoginCodeAnswer{Code: code})
}
