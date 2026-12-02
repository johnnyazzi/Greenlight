// Package auth handles password hashing, login session tokens (JWT) and API tokens.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// Roles, from least to most privileged.
const (
	RoleViewer = "viewer" // read only
	RoleTester = "tester" // + record results, write test cases, attachments
	RoleLead   = "lead"   // + manage projects, sections, runs, plans, milestones, deletes
	RoleAdmin  = "admin"  // + manage users
)

var roleRank = map[string]int{RoleViewer: 0, RoleTester: 1, RoleLead: 2, RoleAdmin: 3}

func ValidRole(r string) bool { _, ok := roleRank[r]; return ok }

// HasRole reports whether role is at least as privileged as min.
func HasRole(role, min string) bool {
	r, ok := roleRank[role]
	return ok && r >= roleRank[min]
}

func HashPassword(pw string) (string, error) {
	if len(pw) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// dummyHash lets a sign-in for an unknown email take as long as one for a real
// account, so response time does not reveal which emails exist.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("greenlight-timing-equaliser"), bcrypt.DefaultCost)

func DummyHash() string { return string(dummyHash) }

const sessionTTL = 12 * time.Hour

func IssueSession(secret []byte, userID int64) (string, time.Time, error) {
	exp := time.Now().Add(sessionTTL)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(userID, 10),
		ExpiresAt: jwt.NewNumericDate(exp),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		Issuer:    "greenlight",
	})
	s, err := tok.SignedString(secret)
	return s, exp, err
}

func ParseSession(secret []byte, token string) (int64, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("greenlight"), jwt.WithExpirationRequired())
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(claims.Subject, 10, 64)
}

// APITokenPrefix marks API tokens so they can be told apart from session JWTs.
const APITokenPrefix = "glt_"

// NewAPIToken returns the plaintext token (shown once) and its storage hash.
func NewAPIToken() (plain, hash, display string, err error) {
	b := make([]byte, 24)
	if _, err = rand.Read(b); err != nil {
		return
	}
	plain = APITokenPrefix + hex.EncodeToString(b)
	hash = HashAPIToken(plain)
	display = plain[:len(APITokenPrefix)+6]
	return
}

func HashAPIToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// RandomKey returns a random hex string for storage keys.
func RandomKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err))
	}
	return hex.EncodeToString(b)
}
