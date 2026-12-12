package service

import (
	"fmt"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

// ProductionBcryptCost is the bcrypt cost used in production. It never changes
// at runtime — NeedsRehash always compares against this value so a hash at
// cost 10 is correctly flagged as needing rehash regardless of how tests
// lowered the hashing cost.
const ProductionBcryptCost = 12

var (
	// BcryptCost is the cost used when GENERATING hashes. Lowerable via
	// SetBcryptCostForTest to keep the test suite inside the 10-min CI
	// timeout (see audit HIGH-005). In production this stays at
	// ProductionBcryptCost.
	BcryptCost     = ProductionBcryptCost
	MinPasswordLen = 8
	MaxPasswordLen = 72 // bcrypt limit
)

// SetBcryptCostForTest lowers the bcrypt cost used by service code paths
// when running under `go test`. Production binaries keep BcryptCost at
// ProductionBcryptCost; the testing.Testing() guard makes this setter a
// no-op when called outside `go test`, so production callers (including
// another package's production code) cannot lower the cost process-wide.
func SetBcryptCostForTest(c int) {
	if !testing.Testing() {
		return
	}
	BcryptCost = c
}

var commonPasswords = map[string]bool{
	"password": true, "12345678": true, "123456789": true, "1234567890": true,
	"qwerty123": true, "password1": true, "iloveyou": true, "admin123": true,
	"welcome1": true, "monkey123": true, "dragon12": true, "master12": true,
	"letmein1": true, "football": true, "baseball": true, "shadow12": true,
	"trustno1": true, "sunshine": true, "princess": true, "starwars": true,
	"whatever": true, "qwertyui": true, "passw0rd": true, "abcdefgh": true,
	"12341234": true, "11111111": true, "00000000": true, "password123": true,
	"admin1234": true, "changeme": true, "testtest": true, "qwerty12": true,
}

// clientTrimRune reports whether r is stripped by the client's
// String.prototype.trim: Unicode whitespace plus U+FEFF (the byte-order mark),
// which JavaScript trims but Go's unicode.IsSpace does not.
func clientTrimRune(r rune) bool {
	return unicode.IsSpace(r) || r == '\uFEFF'
}

func ValidatePassword(password string) error {
	if len(password) < MinPasswordLen {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLen)
	}
	if len(password) > MaxPasswordLen {
		return fmt.Errorf("password must be at most %d characters", MaxPasswordLen)
	}
	// The length checks above measure the password as stored, but the
	// common-password check ignores surrounding padding: clients submit the
	// secret verbatim, so " password1 " must not slip past the blacklist that
	// rejects "password1". The padding is stripped with the same rule the
	// client's String.prototype.trim uses, because unicode.IsSpace alone
	// misses U+FEFF (which JS strips), leaving a zero-width bypass.
	if commonPasswords[strings.ToLower(strings.TrimFunc(password, clientTrimRune))] {
		return fmt.Errorf("password is too common, please choose a stronger one")
	}
	return nil
}

func NeedsRehash(hash string) bool {
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		return false
	}
	return cost < ProductionBcryptCost
}
